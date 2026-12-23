#pragma once
// The Backups tab: the plugin's profile backups (Release 1.2; design in the project's
// claude/backup-design.md). Back up now, the list of backups with Restore, the schedule and
// every other option (Sanoid's), and the status. Everything goes through the plugin (it runs as
// root and owns the backup folder); scripts are only shown, since they're set with sudo.

#include <QCheckBox>
#include <QComboBox>
#include <QDateTime>
#include <QFileDialog>
#include <QFormLayout>
#include <QGridLayout>
#include <QGroupBox>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QLocale>
#include <QMessageBox>
#include <QPushButton>
#include <QSpinBox>
#include <QToolButton>
#include <QTreeWidget>
#include <QVBoxLayout>
#include <functional>
#include <map>
#include <optional>
#include <vector>

class BackupPanel : public QWidget
{
public:
    // call sends a "backup" request to the plugin and returns its answer (the "backup" object),
    // or nothing with err set.
    std::function<std::optional<QJsonObject>(const QJsonObject &op, QString *err)> call;

    explicit BackupPanel(QWidget *parent = nullptr) : QWidget(parent)
    {
        auto *outer = new QVBoxLayout(this);
        auto *intro = new QLabel(QStringLiteral(
            "Backups of Akvarell's settings and of the devices it touches (their lighting, effects, ranges, "
            "brightness and Strips). CoolerControl's own settings aren't included: it has its own backup. "
            "A restore puts everything back at once, but leaves the D5 Next's pump and fan settings alone."));
        intro->setWordWrap(true);
        outer->addWidget(intro);

        // Status
        auto *statusBox = new QGroupBox(QStringLiteral("Status"));
        auto *sv = new QVBoxLayout(statusBox);
        status_ = new QLabel;
        status_->setWordWrap(true);
        status_->setTextFormat(Qt::RichText);
        sv->addWidget(status_);
        outer->addWidget(statusBox);

        // Backups
        auto *listBox = new QGroupBox(QStringLiteral("Backups"));
        auto *lv = new QVBoxLayout(listBox);
        list_ = new QTreeWidget;
        list_->setColumnCount(3);
        list_->setHeaderLabels({QStringLiteral("Taken"), QStringLiteral("Kind"), QStringLiteral("Size")});
        list_->setRootIsDecorated(false);
        list_->setSelectionMode(QAbstractItemView::SingleSelection);
        list_->header()->setSectionResizeMode(0, QHeaderView::Stretch);
        list_->setMinimumHeight(160);
        lv->addWidget(list_);
        auto *lb = new QHBoxLayout;
        auto *now = new QPushButton(QStringLiteral("Back up now"));
        primary(now);
        restore_ = new QPushButton(QStringLiteral("Restore\u2026"));
        restore_->setEnabled(false);
        auto *refresh = new QPushButton(QStringLiteral("Refresh"));
        lb->addWidget(now);
        lb->addWidget(restore_);
        lb->addStretch(1);
        lb->addWidget(refresh);
        lv->addLayout(lb);
        message_ = new QLabel;
        message_->setWordWrap(true);
        lv->addWidget(message_);
        outer->addWidget(listBox);
        connect(list_, &QTreeWidget::itemSelectionChanged, this,
                [this] { restore_->setEnabled(!list_->selectedItems().isEmpty()); });
        connect(now, &QPushButton::clicked, this, [this] { request(QStringLiteral("now")); });
        connect(refresh, &QPushButton::clicked, this, [this] { request(QStringLiteral("status")); });
        connect(restore_, &QPushButton::clicked, this, [this] { askRestore(); });

        // Options
        auto *optBox = new QGroupBox(QStringLiteral("Options"));
        auto *ov = new QVBoxLayout(optBox);
        auto *form = new QFormLayout;
        auto *where = new QHBoxLayout;
        path_ = new QLineEdit;
        path_->setPlaceholderText(QStringLiteral("the plugin's folder (default)"));
        auto *browse = new QPushButton(QStringLiteral("Choose\u2026"));
        where->addWidget(path_, 1);
        where->addWidget(browse);
        form->addRow(QStringLiteral("Location"), where);
        connect(browse, &QPushButton::clicked, this, [this] {
            const QString d = QFileDialog::getExistingDirectory(this, QStringLiteral("Backup location"), path_->text());
            if (!d.isEmpty())
                path_->setText(d);
        });
        preset_ = new QComboBox;
        form->addRow(QStringLiteral("Preset"), preset_);
        autosnap_ = new QCheckBox(QStringLiteral("Take scheduled backups"));
        autoprune_ = new QCheckBox(QStringLiteral("Remove old scheduled backups (beyond each level's count)"));
        skip_ = new QCheckBox(QStringLiteral("Skip a scheduled backup when nothing changed since that level's last one"));
        form->addRow(QString(), autosnap_);
        form->addRow(QString(), autoprune_);
        form->addRow(QString(), skip_);
        ov->addLayout(form);
        auto *pathNote = new QLabel(QStringLiteral(
            "Changing the location moves the backups there. A folder outside the plugin's may need its systemd "
            "service to be allowed to write there (see README)."));
        pathNote->setWordWrap(true);
        ov->addWidget(pathNote);

        // The schedule: one row per level, its count and when it's taken.
        auto *sched = new QGroupBox(QStringLiteral("Schedule (0 = level off)"));
        auto *sg = new QGridLayout(sched);
        sg->addWidget(new QLabel(QStringLiteral("<b>Level</b>")), 0, 0);
        sg->addWidget(new QLabel(QStringLiteral("<b>Keep</b>")), 0, 1);
        sg->addWidget(new QLabel(QStringLiteral("<b>When</b>")), 0, 2);
        const QStringList levels = {"frequently", "hourly", "daily", "weekly", "monthly", "yearly"};
        int r = 1;
        for (const QString &l : levels) {
            sg->addWidget(new QLabel(l.left(1).toUpper() + l.mid(1)), r, 0);
            sg->addWidget(spin(l, 0, 99999), r, 1);
            auto *when = new QHBoxLayout;
            if (l == QLatin1String("frequently")) {
                when->addWidget(new QLabel(QStringLiteral("every")));
                when->addWidget(spin(QStringLiteral("frequent_period"), 1, 1440));
                when->addWidget(new QLabel(QStringLiteral("minutes")));
            } else if (l == QLatin1String("hourly")) {
                when->addWidget(new QLabel(QStringLiteral("at minute")));
                when->addWidget(spin(QStringLiteral("hourly_min"), 0, 59));
            } else if (l == QLatin1String("daily")) {
                when->addWidget(new QLabel(QStringLiteral("at")));
                timeSpins(when, QStringLiteral("daily"));
            } else if (l == QLatin1String("weekly")) {
                auto *wd = combo(QStringLiteral("weekly_wday"), {{0, "Sunday"}, {1, "Monday"}, {2, "Tuesday"}, {3, "Wednesday"},
                                                                 {4, "Thursday"}, {5, "Friday"}, {6, "Saturday"}});
                when->addWidget(new QLabel(QStringLiteral("on")));
                when->addWidget(wd);
                when->addWidget(new QLabel(QStringLiteral("at")));
                timeSpins(when, QStringLiteral("weekly"));
            } else if (l == QLatin1String("monthly")) {
                when->addWidget(new QLabel(QStringLiteral("on day")));
                when->addWidget(spin(QStringLiteral("monthly_mday"), 1, 31));
                when->addWidget(new QLabel(QStringLiteral("at")));
                timeSpins(when, QStringLiteral("monthly"));
            } else {
                std::vector<std::pair<int, const char *>> months = {
                    {1, "January"}, {2, "February"}, {3, "March"}, {4, "April"}, {5, "May"}, {6, "June"},
                    {7, "July"}, {8, "August"}, {9, "September"}, {10, "October"}, {11, "November"}, {12, "December"}};
                when->addWidget(new QLabel(QStringLiteral("on")));
                when->addWidget(combo(QStringLiteral("yearly_mon"), months));
                when->addWidget(spin(QStringLiteral("yearly_mday"), 1, 31));
                when->addWidget(new QLabel(QStringLiteral("at")));
                timeSpins(when, QStringLiteral("yearly"));
            }
            when->addStretch(1);
            sg->addLayout(when, r, 2);
            r++;
        }
        sg->setColumnStretch(2, 1);
        ov->addWidget(sched);

        // Advanced: pruning, scripts, monitoring.
        auto *adv = new QToolButton;
        adv->setText(QStringLiteral("Advanced: pruning, scripts and monitoring"));
        adv->setCheckable(true);
        adv->setToolButtonStyle(Qt::ToolButtonTextBesideIcon);
        adv->setArrowType(Qt::RightArrow);
        adv->setAutoRaise(true);
        ov->addWidget(adv);
        auto *advBox = new QWidget;
        advBox->setVisible(false);
        connect(adv, &QToolButton::toggled, this, [adv, advBox](bool on) {
            advBox->setVisible(on);
            adv->setArrowType(on ? Qt::DownArrow : Qt::RightArrow);
        });
        auto *af = new QFormLayout(advBox);
        auto *defer = spin(QStringLiteral("prune_defer"), 0, 100);
        defer->setSuffix(QStringLiteral(" %"));
        af->addRow(QStringLiteral("Prune only when the disk is at least (0 = always)"), defer);
        auto *timeout = spin(QStringLiteral("script_timeout"), -1, 86400);
        timeout->setSuffix(QStringLiteral(" s"));
        af->addRow(QStringLiteral("Script time limit (0 = none)"), timeout);
        af->addRow(QString(), check(QStringLiteral("no_inconsistent_snapshot"),
                                    QStringLiteral("Skip the backup when the pre-backup script fails")));
        af->addRow(QString(), check(QStringLiteral("force_post_snapshot_script"),
                                    QStringLiteral("Run the post-backup script even when the pre-backup script failed")));
        scripts_ = new QLabel;
        scripts_->setWordWrap(true);
        scripts_->setStyleSheet(QStringLiteral("color: #e0a030;")); // the sudo note stands out, like the rotation warning
        scripts_->setTextFormat(Qt::RichText);
        af->addRow(QStringLiteral("Scripts"), scripts_);
        af->addRow(QString(), check(QStringLiteral("monitor"), QStringLiteral("Monitor the backups (status above, plugin log)")));
        af->addRow(QString(), check(QStringLiteral("monitor_dont_warn"), QStringLiteral("Don't warn")));
        af->addRow(QString(), check(QStringLiteral("monitor_dont_crit"), QStringLiteral("Don't report critical")));
        auto *ages = new QGridLayout;
        ages->addWidget(new QLabel(QStringLiteral("<b>Newest older than</b>")), 0, 0);
        ages->addWidget(new QLabel(QStringLiteral("<b>warn</b>")), 0, 1);
        ages->addWidget(new QLabel(QStringLiteral("<b>critical</b>")), 0, 2);
        int ar = 1;
        for (const QString &l : levels) {
            ages->addWidget(new QLabel(l.left(1).toUpper() + l.mid(1)), ar, 0);
            ages->addWidget(text(l + QStringLiteral("_warn")), ar, 1);
            ages->addWidget(text(l + QStringLiteral("_crit")), ar, 2);
            ar++;
        }
        af->addRow(QStringLiteral("Ages (e.g. 90m, 28h, 32d; 0 = off)"), ages);
        auto *capW = spin(QStringLiteral("capacity_warn"), 0, 100);
        capW->setSuffix(QStringLiteral(" %"));
        auto *capC = spin(QStringLiteral("capacity_crit"), 0, 100);
        capC->setSuffix(QStringLiteral(" %"));
        auto *caps = new QHBoxLayout;
        caps->addWidget(new QLabel(QStringLiteral("warn at")));
        caps->addWidget(capW);
        caps->addWidget(new QLabel(QStringLiteral("critical at")));
        caps->addWidget(capC);
        caps->addStretch(1);
        af->addRow(QStringLiteral("Disk use"), caps);
        ov->addWidget(advBox);

        auto *save = new QPushButton(QStringLiteral("Save options"));
        primary(save);
        auto *sb = new QHBoxLayout;
        sb->addStretch(1);
        sb->addWidget(save);
        ov->addLayout(sb);
        connect(save, &QPushButton::clicked, this, [this] { saveOptions(); });
        outer->addWidget(optBox);
        outer->addStretch(1);
    }

    // refresh asks the plugin for the status, options and list (when the tab is shown).
    void refresh() { request(QStringLiteral("status")); }

private:
    // primary makes a button stand out in the theme's accent color, like the plugin page's
    // main buttons.
    static void primary(QPushButton *b)
    {
        b->setStyleSheet(QStringLiteral("QPushButton { background: palette(highlight); color: palette(highlighted-text); "
                                        "font-weight: bold; padding: 4px 14px; border-radius: 4px; }"
                                        "QPushButton:disabled { background: palette(mid); }"));
    }

    QSpinBox *spin(const QString &key, int lo, int hi)
    {
        auto *s = new QSpinBox;
        s->setRange(lo, hi);
        ints_[key] = s;
        return s;
    }
    QCheckBox *check(const QString &key, const QString &label)
    {
        auto *c = new QCheckBox(label);
        bools_[key] = c;
        return c;
    }
    QLineEdit *text(const QString &key)
    {
        auto *e = new QLineEdit;
        e->setMaximumWidth(90);
        texts_[key] = e;
        return e;
    }
    QComboBox *combo(const QString &key, const std::vector<std::pair<int, const char *>> &items)
    {
        auto *c = new QComboBox;
        for (const auto &[v, label] : items)
            c->addItem(QString::fromLatin1(label), v);
        combos_[key] = c;
        return c;
    }
    void timeSpins(QHBoxLayout *h, const QString &level)
    {
        auto *hour = spin(level + QStringLiteral("_hour"), 0, 23);
        auto *min = spin(level + QStringLiteral("_min"), 0, 59);
        hour->setSuffix(QStringLiteral(" h"));
        min->setSuffix(QStringLiteral(" min"));
        h->addWidget(hour);
        h->addWidget(min);
    }

    void request(const QString &action, const QJsonObject &extra = {})
    {
        if (!call)
            return;
        QJsonObject op = extra;
        op.insert(QStringLiteral("action"), action);
        QString err;
        setCursor(Qt::WaitCursor);
        const auto rep = call(op, &err);
        unsetCursor();
        if (!rep) {
            message_->setText(QStringLiteral("\u26a0 ") + err);
            return;
        }
        showReply(*rep);
    }

    void askRestore()
    {
        const auto sel = list_->selectedItems();
        if (sel.isEmpty())
            return;
        const QString name = sel.first()->data(0, Qt::UserRole).toString();
        const auto answer = QMessageBox::question(
            this, QStringLiteral("Restore backup"),
            QStringLiteral("Restore %1?\n\nThe plugin takes a backup of how things are now first, so this can be undone. "
                           "Akvarell's settings and the devices' lighting, effects, ranges, brightness and Strips go back to "
                           "the backup; the D5 Next's pump and fan settings stay as they are.")
                .arg(sel.first()->text(0)));
        if (answer == QMessageBox::Yes)
            request(QStringLiteral("restore"), {{QStringLiteral("file"), name}});
    }

    static QString stateText(const QString &s)
    {
        if (s == QLatin1String("crit"))
            return QStringLiteral("<span style='color:#e05050'><b>critical</b></span>");
        if (s == QLatin1String("warn"))
            return QStringLiteral("<span style='color:#e0a030'><b>warning</b></span>");
        if (s == QLatin1String("off"))
            return QStringLiteral("off");
        return QStringLiteral("<span style='color:#50b050'>ok</span>");
    }
    static QString when(const QJsonValue &v)
    {
        const QDateTime t = QDateTime::fromString(v.toString(), Qt::ISODate);
        if (!t.isValid() || t.date().year() < 2000)
            return QStringLiteral("\u2013");
        return QLocale().toString(t.toLocalTime(), QLocale::ShortFormat);
    }

    void showReply(const QJsonObject &rep)
    {
        // Message
        const QString err = rep.value(QStringLiteral("error")).toString();
        QString msg = rep.value(QStringLiteral("message")).toString();
        const QJsonObject res = rep.value(QStringLiteral("restore")).toObject();
        auto join = [](const QJsonValue &v) {
            QStringList out;
            for (const QJsonValue &x : v.toArray())
                out << x.toString();
            return out.join(QStringLiteral(", "));
        };
        if (!res.isEmpty()) {
            if (const QString s = join(res.value(QStringLiteral("skipped"))); !s.isEmpty())
                msg += QStringLiteral("\nSkipped: ") + s;
            if (const QString w = join(res.value(QStringLiteral("warnings"))); !w.isEmpty())
                msg += QStringLiteral("\n\u26a0 ") + w;
        }
        if (!err.isEmpty())
            msg = QStringLiteral("\u26a0 ") + err + (msg.isEmpty() ? QString() : QStringLiteral("\n") + msg);
        if (!msg.isEmpty() || rep.value(QStringLiteral("ok")).toBool())
            message_->setText(msg);

        // Status
        const QJsonObject st = rep.value(QStringLiteral("status")).toObject();
        QString html = QStringLiteral("<table cellspacing='6'><tr><th align='left'>Level</th><th>Kept</th>"
                                      "<th align='left'>Newest</th><th align='left'>Next</th><th align='left'>State</th></tr>");
        for (const QJsonValue &lv : st.value(QStringLiteral("levels")).toArray()) {
            const QJsonObject l = lv.toObject();
            const int keep = l.value(QStringLiteral("keep")).toInt();
            if (keep <= 0)
                continue;
            const QString name = l.value(QStringLiteral("level")).toString();
            html += QStringLiteral("<tr><td>%1</td><td align='center'>%2 of %3</td><td>%4</td><td>%5</td><td>%6</td></tr>")
                        .arg(name.left(1).toUpper() + name.mid(1))
                        .arg(l.value(QStringLiteral("count")).toInt())
                        .arg(keep)
                        .arg(when(l.value(QStringLiteral("newest"))), when(l.value(QStringLiteral("next"))),
                             stateText(l.value(QStringLiteral("state")).toString()));
        }
        html += QStringLiteral("</table>");
        html += QStringLiteral("<p>Disk use %1 % (%2) \u00b7 in %3</p>")
                    .arg(st.value(QStringLiteral("capacity")).toInt())
                    .arg(stateText(st.value(QStringLiteral("capacity_state")).toString()),
                         st.value(QStringLiteral("dir")).toString().toHtmlEscaped());
        if (const QString le = st.value(QStringLiteral("last_error")).toString(); !le.isEmpty())
            html += QStringLiteral("<p><span style='color:#e0a030'>\u26a0 %1</span></p>").arg(le.toHtmlEscaped());
        status_->setText(html);

        // List
        list_->clear();
        for (const QJsonValue &fv : rep.value(QStringLiteral("list")).toArray()) {
            const QJsonObject f = fv.toObject();
            auto *it = new QTreeWidgetItem(
                {when(f.value(QStringLiteral("taken"))), f.value(QStringLiteral("reason")).toString(),
                 QStringLiteral("%1 KB").arg(f.value(QStringLiteral("size")).toDouble() / 1024, 0, 'f', 1)});
            it->setData(0, Qt::UserRole, f.value(QStringLiteral("name")).toString());
            list_->addTopLevelItem(it);
        }
        restore_->setEnabled(false);

        // Options: the resolved values, and the ones set (to send back only what changed).
        options_ = rep.value(QStringLiteral("options")).toObject();
        set_ = rep.value(QStringLiteral("set")).toObject();
        path_->setText(set_.value(QStringLiteral("path")).toString());
        preset_->blockSignals(true);
        preset_->clear();
        preset_->addItem(QStringLiteral("(none)"), QString());
        for (const QJsonValue &p : rep.value(QStringLiteral("presets")).toArray())
            preset_->addItem(p.toString(), p.toString());
        preset_->setCurrentIndex(std::max(0, preset_->findData(options_.value(QStringLiteral("use_template")).toString())));
        preset_->blockSignals(false);
        autosnap_->setChecked(options_.value(QStringLiteral("autosnap")).toBool());
        autoprune_->setChecked(options_.value(QStringLiteral("autoprune")).toBool());
        skip_->setChecked(options_.value(QStringLiteral("skip_unchanged")).toBool());
        for (auto &[k, w] : ints_)
            w->setValue(options_.value(k).toInt());
        for (auto &[k, w] : bools_)
            w->setChecked(options_.value(k).toBool());
        for (auto &[k, w] : texts_)
            w->setText(options_.value(k).toString());
        for (auto &[k, w] : combos_)
            w->setCurrentIndex(std::max(0, w->findData(options_.value(k).toInt())));
        QStringList scripts;
        for (const char *k : {"pre_snapshot_script", "post_snapshot_script", "pre_pruning_script", "pruning_script"}) {
            const QString v = options_.value(QLatin1String(k)).toString();
            scripts << QStringLiteral("%1: %2").arg(QLatin1String(k), v.isEmpty() ? QStringLiteral("none") : v.toHtmlEscaped());
        }
        scripts_->setText(scripts.join(QStringLiteral("<br>")) +
                          QStringLiteral("<br><i>Scripts run as root, so they're set only with sudo "
                                         "(<tt>sudo ~/.local/bin/akvarell backup set post_snapshot_script=NAME</tt>), "
                                         "from files root put in the plugin folder's backup-scripts/.</i>"));
    }

    // saveOptions sends the options as set, with each value that differs from what's in effect
    // now changed, so values still following the preset or the defaults keep doing so.
    void saveOptions()
    {
        QJsonObject out = set_;
        auto put = [&](const QString &k, const QJsonValue &v) {
            if (v != options_.value(k))
                out.insert(k, v);
        };
        const QString path = path_->text().trimmed();
        if (path.isEmpty())
            out.remove(QStringLiteral("path"));
        else
            out.insert(QStringLiteral("path"), path);
        const QString preset = preset_->currentData().toString();
        if (preset.isEmpty())
            out.remove(QStringLiteral("use_template"));
        else
            out.insert(QStringLiteral("use_template"), preset);
        put(QStringLiteral("autosnap"), autosnap_->isChecked());
        put(QStringLiteral("autoprune"), autoprune_->isChecked());
        put(QStringLiteral("skip_unchanged"), skip_->isChecked());
        for (auto &[k, w] : ints_)
            put(k, w->value());
        for (auto &[k, w] : bools_)
            put(k, w->isChecked());
        for (auto &[k, w] : texts_)
            put(k, w->text().trimmed());
        for (auto &[k, w] : combos_)
            put(k, w->currentData().toInt());
        request(QStringLiteral("set"), {{QStringLiteral("options"), out}});
    }

    QLabel *status_ = nullptr, *message_ = nullptr, *scripts_ = nullptr;
    QTreeWidget *list_ = nullptr;
    QPushButton *restore_ = nullptr;
    QLineEdit *path_ = nullptr;
    QComboBox *preset_ = nullptr;
    QCheckBox *autosnap_ = nullptr, *autoprune_ = nullptr, *skip_ = nullptr;
    std::map<QString, QSpinBox *> ints_;
    std::map<QString, QCheckBox *> bools_;
    std::map<QString, QLineEdit *> texts_;
    std::map<QString, QComboBox *> combos_;
    QJsonObject options_, set_;
};
