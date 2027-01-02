#!/usr/bin/env bash
# Install the Akvarell CoolerControl plugin. Run as root: sudo bash install.sh
# Over an aquapx 1.x install (Akvarell's name before 2.0) it also moves that install's settings
# and backups, and the saved CoolerControl settings for its devices. With --without-missing it
# does that even if a device with saved settings isn't connected.
set -euo pipefail

[ "$(id -u)" -eq 0 ] || { echo "run as root: sudo bash $0" >&2; exit 1; }

src="$(cd "$(dirname "$0")" && pwd)"
dest=/var/lib/coolercontrol/plugins/akvarell
old=/var/lib/coolercontrol/plugins/aquapx # 1.x

migrate_args=()
for a in "$@"; do
	case "$a" in
	--without-missing) migrate_args+=("$a") ;;
	*)
		echo "usage: sudo bash $0 [--without-missing]" >&2
		exit 1
		;;
	esac
done

# Both binaries are built as your user (root often has no Go toolchain), then installed here.
for b in akvarell-plugin akvarell; do
	[ -x "$src/bin/$b" ] || {
		echo "missing $src/bin/$b; build first:" >&2
		echo "  go build -o bin/akvarell-plugin ./cmd/akvarell-plugin && go build -o bin/akvarell ./cmd/akvarell" >&2
		exit 1
	}
done

# The CLI goes where only root can change it: it's run with sudo, so a program of the user's that
# could replace it would become root. Up to 2.2 it was in the invoking user's ~/.local/bin.
cli_dest=/usr/local/bin
cli_user="${SUDO_USER:-root}"
user_bin="$(getent passwd "$cli_user" | cut -d: -f6)/.local/bin"

migrated=
if [ -d "$old" ]; then
	echo "Found aquapx 1.x: moving it to Akvarell."
	# Stops here, with nothing changed, if anything doesn't match.
	"$src/bin/akvarell" migrate --check "${migrate_args[@]}"
	echo
	echo "Close the CoolerControl window now if it's open: it could write its old settings back."
	if [ -t 0 ]; then
		read -r -p "Press Enter to go on, or Ctrl-C to stop (nothing has been changed yet). "
	fi
	# CoolerControl's own backup, on top of the copies the migration keeps.
	coolercontrold backup || echo "CoolerControl's own backup didn't work; the changed files are still copied first" >&2
	# If anything fails from here on, don't leave the fans without coolercontrold.
	trap 'systemctl start coolercontrold' EXIT
	systemctl stop coolercontrold
	systemctl stop cc-plugin-aquapx 2>/dev/null || true
	"$src/bin/akvarell" migrate "${migrate_args[@]}"
	migrated=1

	# What 1.x leaves behind. CoolerControl doesn't remove the service of a plugin that's gone.
	rm -f /etc/systemd/system/cc-plugin-aquapx.service /usr/local/bin/aquapx /run/aquapx.sock /run/aquapx-ui.sock
	sudo -u "$cli_user" rm -f "$user_bin/aquapx"
	systemctl daemon-reload
	if command -v semanage >/dev/null 2>&1; then
		semanage fcontext -d "$old/aquapx-plugin" 2>/dev/null || true
	fi
fi

install -d -m 0755 "$dest"
install -m 0755 "$src/bin/akvarell-plugin" "$dest/akvarell-plugin"
install -m 0644 "$src/manifest.toml" "$dest/manifest.toml"
# The user allowed to use the settings socket (/run/akvarell-ui.sock) that Akvarell's own
# settings windows talk to: the user who ran sudo.
if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ]; then
	id -u "$SUDO_USER" >"$dest/ui-owner"
fi

# The password dialog for changing the LEAKSHIELD's alarms in the settings window (polkit). Every
# polkit reads /usr/share, which is read-only on image-based distros (Bazzite, Fedora Atomic);
# those have polkit 126 or newer, which reads /etc too.
policy=io.github.leiesoldat.akvarell.policy
policy_ok=
if command -v pkcheck >/dev/null 2>&1; then
	for d in /usr/share/polkit-1/actions /etc/polkit-1/actions; do
		if install -D -m 0644 "$src/polkit/$policy" "$d/$policy" 2>/dev/null; then
			if command -v restorecon >/dev/null 2>&1; then restorecon "$d/$policy" || true; fi
			policy_ok=1
			break
		fi
	done
fi

# The settings page CoolerControl shows for the plugin (Blend, sensor and Farbwerk ranges).
install -d -m 0755 "$dest/ui"
# The page gets the outputs and their lighting modes (from the code) filled in by the CLI.
"$src/bin/akvarell" ui-page "$src/ui/index.html" >"$dest/ui/index.html"
chmod 0644 "$dest/ui/index.html"
install -d -m 0755 "$cli_dest"
install -m 0755 -o root -g root "$src/bin/akvarell" "$cli_dest/akvarell"
# The copy from 2.2 and earlier would be found first. Removed as the user, whose folder it is.
cli_moved=
if [ -e "$user_bin/akvarell" ] || [ -L "$user_bin/akvarell" ]; then
	if sudo -u "$cli_user" rm -f "$user_bin/akvarell"; then
		cli_moved=1
	else
		echo "couldn't remove the old $user_bin/akvarell; please delete it" >&2
	fi
fi
if command -v restorecon >/dev/null 2>&1; then
	restorecon "$cli_dest/akvarell" || true
fi

# systemd (init_t) can't execute var_lib_t files under SELinux; label only the binary.
# Note: this label is lost if the plugin directory is deleted and recreated.
if command -v selinuxenabled >/dev/null 2>&1 && selinuxenabled; then
	if command -v semanage >/dev/null 2>&1; then
		semanage fcontext -a -t bin_t "$dest/akvarell-plugin" 2>/dev/null ||
			semanage fcontext -m -t bin_t "$dest/akvarell-plugin"
		restorecon "$dest/akvarell-plugin" # apply the rule to the file just installed
	else
		# No semanage (policycoreutils-python-utils): label the file directly. A relabel of
		# /var/lib would undo this; install semanage to make it permanent.
		echo "semanage not found; labeling the plugin with chcon (not permanent)" >&2
		chcon -t bin_t "$dest/akvarell-plugin"
	fi
fi

# Restarting coolercontrold also restarts the plugin's service (cc-plugin-akvarell), which
# loads the new binary. CoolerControl's plugin Rescan (5.1.2+) can't do this for Akvarell: it
# re-reads manifests and registers new plugins, but a device plugin's devices are registered
# only at the daemon's start (Rescan marks it "restart_required"), and the per-plugin restart
# endpoint is for integration plugins only (checked in CoolerControl's source, 2026-12-21). Don't restart the plugin separately afterwards: coolercontrold
# re-applies its saved lighting settings right after starting, and a second plugin restart
# would cut those requests off ("broken pipe" / "No such file or directory" errors).
systemctl restart coolercontrold
trap - EXIT
echo "installed plugin to $dest and CLI to $cli_dest/akvarell"
if [ -n "$cli_moved" ]; then
	echo "The CLI has moved: the copy in $user_bin was removed. If a script of yours uses that path,"
	echo "change it to $cli_dest/akvarell. In a terminal that's already open, run 'hash -r' once."
fi
if [ -z "$policy_ok" ]; then
	echo "polkit's password dialog couldn't be set up, so the settings window can't change the"
	echo "LEAKSHIELD's alarms. The plugin page in CoolerControl still can."
elif ! pkaction --action-id io.github.leiesoldat.akvarell.leakshield-alarms >/dev/null 2>&1; then
	echo "To change the LEAKSHIELD's alarms in the settings window, restart the computer once first:"
	echo "polkit (the password dialog) hasn't noticed its new file yet."
fi
if [ -n "$migrated" ]; then
	echo "The settings window from 1.x can't talk to this plugin: get the Akvarell Settings AppImage"
	echo "from the releases (or build ui-iced), and remove the old Aquapx Settings."
fi
