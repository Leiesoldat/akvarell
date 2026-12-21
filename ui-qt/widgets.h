// Widgets shared by the settings window's panels: the pill toggle, the range bar, the color
// wheel (with numbered color handles on its ring), the brightness bar, the palette, the 1-20
// step slider and the fading curve editor.
#pragma once

#include <QAbstractButton>
#include <QHBoxLayout>
#include <QImage>
#include <QLine>
#include <QMouseEvent>
#include <QPainter>
#include <QPainterPath>
#include <QSlider>
#include <QSpinBox>
#include <QWidget>

#include <algorithm>
#include <array>
#include <cmath>
#include <functional>
#include <optional>
#include <vector>

static double hueOf(const QColor &c)
{
    const double h = c.hsvHueF();
    return h < 0 ? 0 : h; // achromatic colors have no hue
}

// ---------------------------------------------------------------------------------------------
// ToggleSwitch: an on/off pill with its label to the right.

class ToggleSwitch : public QAbstractButton
{
public:
    explicit ToggleSwitch(const QString &text = QString(), QWidget *parent = nullptr) : QAbstractButton(parent)
    {
        setText(text);
        setCheckable(true);
        setCursor(Qt::PointingHandCursor);
        setSizePolicy(QSizePolicy::Preferred, QSizePolicy::Fixed);
    }

    QSize sizeHint() const override
    {
        const int textW = text().isEmpty() ? 0 : fontMetrics().horizontalAdvance(text()) + 10;
        return {kW + textW, std::max(kH, fontMetrics().height()) + 4};
    }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPalette pal = palette();
        const QRectF pill(1, (height() - kH) / 2.0, kW - 2, kH);
        const QColor track = isChecked() ? pal.color(QPalette::Highlight) : pal.color(QPalette::Mid);
        p.setPen(Qt::NoPen);
        p.setBrush(isEnabled() ? track : track.darker(130));
        p.drawRoundedRect(pill, kH / 2.0, kH / 2.0);
        const double d = kH - 6;
        const double x = isChecked() ? pill.right() - 3 - d : pill.left() + 3;
        p.setBrush(isEnabled() ? QColor(Qt::white) : QColor(200, 200, 200));
        p.drawEllipse(QRectF(x, pill.top() + 3, d, d));
        if (hasFocus()) {
            p.setPen(QPen(pal.color(QPalette::Highlight), 1));
            p.setBrush(Qt::NoBrush);
            p.drawRoundedRect(pill.adjusted(-1, -1, 1, 1), kH / 2.0 + 1, kH / 2.0 + 1);
        }
        if (!text().isEmpty()) {
            p.setPen(pal.color(isEnabled() ? QPalette::Active : QPalette::Disabled, QPalette::WindowText));
            p.drawText(QRectF(kW + 8, 0, width() - kW - 8, height()), Qt::AlignVCenter | Qt::AlignLeft, text());
        }
    }

private:
    static constexpr int kW = 40, kH = 22;
};


// blendColors returns the color at t (0..1) between a and b as a blend goes: by hue, the short
// way round, or with up always up the hues (red -> yellow -> green -> cyan -> blue -> purple,
// as the Farbwerk blends; checked on hardware 2026-12-08). Saturation and brightness go
// straight from a's to b's. Mixing the RGB values instead would make green -> red olive and
// brown, whichever way it goes.
inline QColor blendColors(const QColor &a, const QColor &b, double t, bool up)
{
    const double h1 = hueOf(a) * 360;
    double span = hueOf(b) * 360 - h1;
    if (up) {
        span = std::fmod(span + 360, 360);
    } else {
        if (span > 180)
            span -= 360;
        if (span <= -180)
            span += 360;
    }
    t = std::clamp(t, 0.0, 1.0);
    const double sat = a.hsvSaturationF() + (b.hsvSaturationF() - a.hsvSaturationF()) * t;
    const double val = a.valueF() + (b.valueF() - a.valueF()) * t;
    const double hue = std::fmod(h1 + span * t + 720, 360) / 360;
    return QColor::fromHsvF(hue, std::clamp(sat, 0.0, 1.0), std::clamp(val, 0.0, 1.0));
}

// ---------------------------------------------------------------------------------------------
// RangeBar

// RangeBar draws [from, to] on a scale from 0, colored cold to hot, with the live reading
// marked when there is one.
class RangeBar : public QWidget
{
public:
    explicit RangeBar(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(34);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    }

    void setRange(double from, double to)
    {
        from_ = from;
        to_ = to;
        update();
    }
    void setReading(std::optional<double> value, const QString &unit)
    {
        value_ = value;
        unit_ = unit;
        update();
    }
    // setColors shows an output's real colors: a at and below From, b at and above To, blended
    // in between (up the hues with hueUp, as the Farbwerk does), and the reading's color beside
    // it. Invalid colors: a plain cold -> hot gradient over the range only.
    void setColors(const QColor &a, const QColor &b, bool hueUp)
    {
        a_ = a;
        b_ = b;
        hueUp_ = hueUp;
        update();
    }

    QSize sizeHint() const override { return {240, 34}; }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPalette pal = palette();

        // Scale: 0 to a little past the highest of the range and the reading.
        double top = std::max(to_, 1.0);
        if (value_)
            top = std::max(top, *value_);
        top *= 1.2;
        const QRectF track(4, 8, width() - 8, 8);
        auto x = [&](double v) { return track.left() + track.width() * std::clamp(v / top, 0.0, 1.0); };

        QPainterPath trackPath;
        trackPath.addRoundedRect(track, 4, 4);
        p.fillPath(trackPath, pal.color(QPalette::Mid));

        const bool real = a_.isValid() && b_.isValid();
        if (real) {
            // The whole track: color 1 up to From, the blend, color 2 from To on.
            const double x1 = x(from_), x2 = std::max(x(to_), x1);
            QLinearGradient g(track.topLeft(), track.topRight());
            const double w = track.width();
            auto at = [&](double px) { return std::clamp((px - track.left()) / w, 0.0, 1.0); };
            g.setColorAt(0, a_);
            g.setColorAt(at(x1), a_);
            constexpr int kSteps = 24;
            for (int i = 1; i < kSteps && x2 > x1; i++) {
                const double f = double(i) / kSteps;
                g.setColorAt(at(x1 + (x2 - x1) * f), blendColors(a_, b_, f, hueUp_));
            }
            g.setColorAt(std::min(1.0, std::max(at(x2), at(x1) + 1e-6)), b_);
            g.setColorAt(1, b_);
            p.fillPath(trackPath, g);
            // Ticks at From and To.
            p.setPen(QPen(pal.color(QPalette::Text), 1));
            for (double tx : {x1, x2})
                p.drawLine(QPointF(tx, track.top() - 2), QPointF(tx, track.bottom() + 2));
        } else if (to_ > from_) {
            const QRectF span(x(from_), track.top(), x(to_) - x(from_), track.height());
            QLinearGradient g(span.topLeft(), span.topRight());
            g.setColorAt(0, QColor(0x3a, 0x7b, 0xd5)); // cold
            g.setColorAt(1, QColor(0xe0, 0x5a, 0x2b)); // hot
            QPainterPath spanPath;
            spanPath.addRoundedRect(span, 4, 4);
            p.fillPath(spanPath, g);
        }

        if (value_) {
            const double vx = x(*value_);
            p.setPen(QPen(pal.color(QPalette::Text), 2));
            p.drawLine(QPointF(vx, track.top() - 5), QPointF(vx, track.bottom() + 5));
            QFont f = font();
            if (f.pointSizeF() > 0)
                f.setPointSizeF(f.pointSizeF() * 0.85);
            p.setFont(f);
            const QString text = QStringLiteral("%1 %2").arg(*value_, 0, 'f', 1).arg(unit_);
            const QFontMetrics fm(f);
            // With real colors, a dot in the reading's color goes before the text.
            const double dot = real ? fm.ascent() * 0.8 : 0, gap = real ? 4 : 0;
            const double tw = fm.horizontalAdvance(text) + dot + gap;
            const double tx = std::max(0.0, std::min(vx - tw / 2, width() - tw));
            if (real) {
                const double f = to_ > from_ ? (*value_ - from_) / (to_ - from_) : (*value_ >= to_ ? 1 : 0);
                p.setPen(QPen(pal.color(QPalette::Text), 1));
                p.setBrush(blendColors(a_, b_, f, hueUp_));
                p.drawEllipse(QRectF(tx, track.bottom() + 5 + (fm.ascent() - dot) / 2 + 1, dot, dot));
            }
            p.setPen(QPen(pal.color(QPalette::Text), 2));
            p.drawText(QPointF(tx + dot + gap, track.bottom() + 5 + fm.ascent()), text);
        }
    }

private:
    QColor a_, b_;
    bool hueUp_ = false;
    double from_ = 0, to_ = 0;
    std::optional<double> value_;
    QString unit_;
};

// ---------------------------------------------------------------------------------------------
// ColorWheel: hue around the circle, saturation from the center. With two or more colors, the
// ring around it shows the gradient 1 -> 2 -> ... with a numbered handle per color: click a
// handle to select that color, drag it round the ring to change its hue.

class ColorWheel : public QWidget
{
public:
    std::function<void(double hue, double sat)> onPick; // the selected color, inside the wheel
    std::function<void(int index, double hue)> onHue;   // a color's ring handle dragged
    std::function<void(int index)> onSelect;            // a color's ring handle clicked

    // A fixed size: resizing the window widens the space beside the color section instead.
    static constexpr int kSize = 290;

    explicit ColorWheel(QWidget *parent = nullptr) : QWidget(parent)
    {
        setFixedSize(kSize, kSize);
        setCursor(Qt::CrossCursor);
    }

    // setHueUp: the ring between two colors always goes up the hues (red -> yellow -> green ->
    // cyan -> blue -> purple -> red), as the Farbwerk blends them, instead of the short way.
    void setHueUp(bool up)
    {
        hueUp_ = up;
        update();
    }

    void setColors(const std::vector<QColor> &cols, int selected)
    {
        cols_ = cols;
        selected_ = selected;
        update();
    }

    QSize sizeHint() const override { return {kSize, kSize}; }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPointF c = center();
        const double r = radius();
        if (wheel_.size() != size() * devicePixelRatioF())
            renderWheel();
        p.drawImage(rect(), wheel_);

        const double ringR = r + kGap + kRing / 2;
        p.setPen(QPen(palette().color(QPalette::Mid), kRing, Qt::SolidLine, Qt::FlatCap));
        p.setBrush(Qt::NoBrush);
        p.drawEllipse(c, ringR, ringR);
        const bool ring = cols_.size() >= 2;
        if (ring) {
            for (size_t i = 0; i + 1 < cols_.size(); i++)
                segment(p, c, ringR, cols_[i], cols_[i + 1]);
        }

        // Markers inside the wheel; the selected one larger.
        for (int i = 0; i < int(cols_.size()); i++)
            marker(p, c, r, cols_[i], i == selected_ || cols_.size() == 1);

        // Numbered handles on the ring, the selected one on top.
        if (ring) {
            for (int i = 0; i < int(cols_.size()); i++)
                if (i != selected_)
                    handle(p, c, ringR, i, false);
            if (selected_ >= 0 && selected_ < int(cols_.size()))
                handle(p, c, ringR, selected_, true);
        }
    }

    void mousePressEvent(QMouseEvent *e) override
    {
        if (!isEnabled())
            return;
        drag_ = handleAt(e->position());
        if (drag_ >= 0) {
            if (onSelect)
                onSelect(drag_);
            return;
        }
        pick(e->position());
    }
    void mouseMoveEvent(QMouseEvent *e) override
    {
        if (!isEnabled() || !(e->buttons() & Qt::LeftButton))
            return;
        if (drag_ >= 0) {
            if (onHue)
                onHue(drag_, angleAt(e->position()));
        } else {
            pick(e->position());
        }
    }
    void mouseReleaseEvent(QMouseEvent *) override { drag_ = -1; }
    void resizeEvent(QResizeEvent *) override { wheel_ = QImage(); }

private:
    static constexpr double kRing = 10, kGap = 8, kHandle = 9;

    QPointF center() const { return QPointF(width() / 2.0, height() / 2.0); }
    double radius() const { return std::min(width(), height()) / 2.0 - kRing - kGap - kHandle; }

    void renderWheel()
    {
        const qreal dpr = devicePixelRatioF();
        wheel_ = QImage(size() * dpr, QImage::Format_ARGB32_Premultiplied);
        wheel_.setDevicePixelRatio(dpr);
        wheel_.fill(Qt::transparent);
        QPainter p(&wheel_);
        p.setRenderHint(QPainter::Antialiasing);
        const QPointF c = center();
        const double r = radius();
        QConicalGradient hue(c, 0);
        for (int i = 0; i <= 12; i++) {
            const double t = i / 12.0;
            hue.setColorAt(t, QColor::fromHsvF(std::min(t, 0.9999), 1, 1));
        }
        p.setPen(Qt::NoPen);
        p.setBrush(hue);
        p.drawEllipse(c, r, r);
        QRadialGradient white(c, r);
        white.setColorAt(0, QColor(255, 255, 255, 255));
        white.setColorAt(1, QColor(255, 255, 255, 0));
        p.setBrush(white);
        p.drawEllipse(c, r, r);
    }

    static QPointF at(const QPointF &c, double r, double hue, double sat)
    {
        const double a = hue * 2 * M_PI;
        return QPointF(c.x() + std::cos(a) * sat * r, c.y() - std::sin(a) * sat * r);
    }

    // The ring from color a's hue to color b's, shaded a -> b, with an arrowhead near b showing
    // the direction: the short way round, or with hueUp_ always up the hues (the Farbwerk:
    // green -> red goes through cyan, blue and purple, checked on hardware 2026-12-08).
    void segment(QPainter &p, const QPointF &c, double ringR, const QColor &a, const QColor &b) const
    {
        const double h1 = hueOf(a) * 360;
        double span = hueOf(b) * 360 - h1;
        if (hueUp_) {
            span = std::fmod(span + 360, 360);
        } else {
            if (span > 180)
                span -= 360;
            if (span <= -180)
                span += 360;
        }
        const QRectF ring(c.x() - ringR, c.y() - ringR, 2 * ringR, 2 * ringR);
        const int steps = std::max(8, int(std::abs(span) / 4));
        for (int i = 0; i < steps; i++) {
            // Each part of the ring in the hue it passes, as the blend shows it.
            const QColor col = blendColors(a, b, (i + 0.5) / steps, hueUp_);
            p.setPen(QPen(col, kRing, Qt::SolidLine, Qt::FlatCap));
            const double from = h1 + span * i / steps, len = span / steps;
            // Qt arcs: 1/16 degree, counter-clockwise from 3 o'clock, like the hues.
            p.drawArc(ring, int(std::round(from * 16)), int(std::round((len + (len >= 0 ? 0.6 : -0.6)) * 16)));
        }
        if (std::abs(span) > 25) {
            // Arrowhead pointing along the ring, a little before b's handle.
            const double ang = (h1 + span - (span > 0 ? 14 : -14)) * M_PI / 180;
            const QPointF tip(c.x() + std::cos(ang) * ringR, c.y() - std::sin(ang) * ringR);
            const double dir = span > 0 ? 1 : -1; // counter-clockwise or clockwise
            const QPointF along(-std::sin(ang) * dir, -std::cos(ang) * dir); // tangent, screen coords
            const QPointF out(std::cos(ang), -std::sin(ang));
            QPolygonF tri;
            tri << tip + along * 5 << tip - along * 3 + out * 4 << tip - along * 3 - out * 4;
            p.setPen(Qt::NoPen);
            p.setBrush(QColor(255, 255, 255, 220));
            p.drawPolygon(tri);
        }
    }

    void marker(QPainter &p, const QPointF &c, double r, const QColor &col, bool selected) const
    {
        const QPointF pt = at(c, r, hueOf(col), col.hsvSaturationF());
        const double rad = selected ? 8 : 5;
        p.setBrush(Qt::NoBrush);
        p.setPen(QPen(Qt::black, 3));
        p.drawEllipse(pt, rad, rad);
        p.setPen(QPen(Qt::white, 1.5));
        p.drawEllipse(pt, rad, rad);
    }

    QPointF handlePos(const QPointF &c, double ringR, int i) const { return at(c, ringR, hueOf(cols_[i]), 1); }

    void handle(QPainter &p, const QPointF &c, double ringR, int i, bool selected) const
    {
        const QPointF pt = handlePos(c, ringR, i);
        const QColor col = cols_[i];
        p.setPen(QPen(selected ? palette().color(QPalette::Highlight) : QColor(0, 0, 0, 180), selected ? 3 : 1.5));
        p.setBrush(col);
        p.drawEllipse(pt, kHandle, kHandle);
        QFont f = font();
        f.setBold(true);
        if (f.pointSizeF() > 0)
            f.setPointSizeF(f.pointSizeF() * 0.8);
        p.setFont(f);
        p.setPen(QColor(col.lightnessF() > 0.55 ? Qt::black : Qt::white));
        p.drawText(QRectF(pt.x() - kHandle, pt.y() - kHandle, 2 * kHandle, 2 * kHandle), Qt::AlignCenter,
                   QString::number(i + 1));
    }

    int handleAt(const QPointF &pos) const
    {
        if (cols_.size() < 2)
            return -1;
        const QPointF c = center();
        const double ringR = radius() + kGap + kRing / 2;
        // The selected handle is drawn on top, so it wins when handles overlap.
        if (selected_ >= 0 && selected_ < int(cols_.size()) &&
            QLineF(pos, handlePos(c, ringR, selected_)).length() <= kHandle + 3)
            return selected_;
        for (int i = 0; i < int(cols_.size()); i++)
            if (QLineF(pos, handlePos(c, ringR, i)).length() <= kHandle + 3)
                return i;
        return -1;
    }

    double angleAt(const QPointF &pos) const
    {
        const QPointF c = center();
        double a = std::atan2(c.y() - pos.y(), pos.x() - c.x()) / (2 * M_PI);
        if (a < 0)
            a += 1;
        return std::min(a, 0.9999);
    }

    void pick(const QPointF &pos)
    {
        if (!onPick)
            return;
        const QPointF c = center();
        const double dist = QLineF(c, pos).length();
        if (dist > radius() + kGap) // outside the wheel: ignore (the ring is for handles)
            return;
        onPick(angleAt(pos), std::clamp(dist / radius(), 0.0, 1.0));
    }

    QImage wheel_;
    std::vector<QColor> cols_{Qt::white};
    bool hueUp_ = false;
    int selected_ = 0;
    int drag_ = -1;
};

// ---------------------------------------------------------------------------------------------
// LimitBar: Color switch's / Bar graph's / Color gradient's bar as aquasuite draws it: the bar
// from its start to its end in the ranges' colors (colorAt), a round handle at each limit
// (drag it along the bar), a line under the selected range, and the reading as a tick. Click a
// range to select it.

class LimitBar : public QWidget
{
public:
    std::function<QColor(double)> colorAt;          // the bar's color at a value
    std::function<void(int index, int value)> onLimit; // a handle dropped at value
    std::function<void(int range)> onSelect;         // a range clicked

    explicit LimitBar(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(44);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
        setMouseTracking(true);
    }
    QSize sizeHint() const override { return {360, 44}; }

    // setBar: the bar's ends, the limits (ascending), the selected range (from the start or
    // limit at its index to the next) and the reading, if any.
    void setBar(int lo, int hi, const QList<int> &limits, int selected, std::optional<double> reading)
    {
        lo_ = lo;
        hi_ = std::max(hi, lo + 1);
        limits_ = limits;
        selected_ = selected;
        reading_ = reading;
        update();
    }

protected:
    QRectF track() const { return QRectF(kPad, 10, width() - 2 * kPad, 14); }
    double xOf(double v) const
    {
        const QRectF t = track();
        return t.left() + t.width() * std::clamp((v - lo_) / double(hi_ - lo_), 0.0, 1.0);
    }
    double valueAt(double x) const
    {
        const QRectF t = track();
        return lo_ + (hi_ - lo_) * std::clamp((x - t.left()) / t.width(), 0.0, 1.0);
    }
    int handleAt(const QPointF &p) const
    {
        for (int i = int(limits_.size()) - 1; i >= 0; i--)
            if (std::abs(p.x() - xOf(limits_.at(i))) <= 8 && std::abs(p.y() - track().center().y()) <= 12)
                return i;
        return -1;
    }

    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPalette pal = palette();
        const QRectF t = track();
        QLinearGradient g(t.topLeft(), t.topRight());
        constexpr int kSteps = 120;
        for (int i = 0; i <= kSteps; i++) {
            const double f = double(i) / kSteps;
            g.setColorAt(f, colorAt ? colorAt(lo_ + f * (hi_ - lo_)) : pal.color(QPalette::Mid));
        }
        QPainterPath path;
        path.addRoundedRect(t, t.height() / 2, t.height() / 2);
        p.fillPath(path, g);

        // The selected range, underlined.
        if (selected_ >= 0) {
            const double a = selected_ == 0 ? lo_ : limits_.value(selected_ - 1, hi_);
            const double b = selected_ < limits_.size() ? limits_.at(selected_) : hi_;
            p.setPen(QPen(pal.color(QPalette::Highlight), 3, Qt::SolidLine, Qt::FlatCap));
            p.drawLine(QPointF(xOf(a), t.bottom() + 4), QPointF(xOf(b), t.bottom() + 4));
        }
        // The reading.
        if (reading_) {
            const double rx = xOf(*reading_);
            p.setPen(QPen(pal.color(QPalette::Text), 2));
            p.drawLine(QPointF(rx, t.top() - 4), QPointF(rx, t.top() + 3));
        }
        // The handles, at the limits (the dragged one where it's being dragged).
        for (int i = 0; i < limits_.size(); i++) {
            const double v = i == drag_ ? dragValue_ : limits_.at(i);
            const QPointF c(xOf(v), t.center().y());
            p.setPen(QPen(QColor(255, 255, 255), 2));
            p.setBrush(QColor(40, 40, 40, 200));
            p.drawEllipse(c, 7, 7);
        }
        // The value of a handle being dragged.
        if (drag_ >= 0) {
            p.setPen(pal.color(QPalette::Text));
            const QString text = QString::number(int(std::round(dragValue_)));
            const QFontMetrics fm(font());
            const double tx = std::clamp(xOf(dragValue_) - fm.horizontalAdvance(text) / 2.0, 0.0,
                                         width() - double(fm.horizontalAdvance(text)));
            p.drawText(QPointF(tx, t.bottom() + 8 + fm.ascent()), text);
        }
    }

    void mousePressEvent(QMouseEvent *e) override
    {
        const QPointF pos = e->position();
        drag_ = handleAt(pos);
        if (drag_ >= 0) {
            dragValue_ = limits_.at(drag_);
            update();
            return;
        }
        // A range clicked: the one the value there lies in.
        const double v = valueAt(pos.x());
        int r = 0;
        while (r < limits_.size() && v >= limits_.at(r))
            r++;
        if (onSelect)
            onSelect(r);
    }
    void mouseMoveEvent(QMouseEvent *e) override
    {
        if (drag_ < 0) {
            setCursor(handleAt(e->position()) >= 0 ? Qt::SizeHorCursor : Qt::PointingHandCursor);
            return;
        }
        // Between its neighbors, so the limits stay ascending.
        const double lo = drag_ > 0 ? limits_.at(drag_ - 1) : lo_;
        const double hi = drag_ + 1 < limits_.size() ? limits_.at(drag_ + 1) : hi_;
        dragValue_ = std::clamp(std::round(valueAt(e->position().x())), lo, hi);
        update();
    }
    void mouseReleaseEvent(QMouseEvent *) override
    {
        if (drag_ < 0)
            return;
        const int i = drag_, v = int(dragValue_);
        drag_ = -1;
        update();
        if (onLimit && v != limits_.at(i))
            onLimit(i, v); // may rebuild the settings, and with them this bar
    }

private:
    static constexpr double kPad = 9;
    int lo_ = 0, hi_ = 100, selected_ = -1, drag_ = -1;
    double dragValue_ = 0;
    QList<int> limits_;
    std::optional<double> reading_;
};

// ---------------------------------------------------------------------------------------------
// BrightnessBar: black to the color at full brightness; click or drag to set the brightness.

class BrightnessBar : public QWidget
{
public:
    std::function<void(double value)> onPick;

    explicit BrightnessBar(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(22);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    }
    void setColor(const QColor &c)
    {
        color_ = c;
        update();
    }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QRectF bar(6, 4, width() - 12, 12);
        QLinearGradient g(bar.topLeft(), bar.topRight());
        g.setColorAt(0, Qt::black);
        g.setColorAt(1, QColor::fromHsvF(hueOf(color_), color_.hsvSaturationF(), 1));
        p.setPen(QPen(palette().color(QPalette::Mid), 1));
        p.setBrush(g);
        p.drawRoundedRect(bar, 3, 3);
        const double x = bar.left() + bar.width() * color_.valueF();
        QPolygonF tri;
        tri << QPointF(x, bar.bottom() - 2) << QPointF(x - 5, bar.bottom() + 6) << QPointF(x + 5, bar.bottom() + 6);
        p.setPen(QPen(Qt::black, 1));
        p.setBrush(palette().color(QPalette::Text));
        p.drawPolygon(tri);
    }
    void mousePressEvent(QMouseEvent *e) override { pick(e->position().x()); }
    void mouseMoveEvent(QMouseEvent *e) override
    {
        if (e->buttons() & Qt::LeftButton)
            pick(e->position().x());
    }

private:
    void pick(double x)
    {
        if (isEnabled() && onPick)
            onPick(std::clamp((x - 6) / (width() - 12), 0.0, 1.0));
    }
    QColor color_ = Qt::white;
};

// ---------------------------------------------------------------------------------------------
// SwatchGrid: a palette of preset colors, two columns.

class SwatchGrid : public QWidget
{
public:
    std::function<void(const QColor &)> onPick;

    explicit SwatchGrid(QWidget *parent = nullptr) : QWidget(parent)
    {
        // Black and white, then hues in steps around the wheel: a full and a lighter row each.
        colors_ = {Qt::black, Qt::white};
        for (int i = 0; i < 15; i++) {
            const double h = i / 15.0;
            colors_.push_back(QColor::fromHsvF(h, 1, 1));
            colors_.push_back(QColor::fromHsvF(std::fmod(h + 1.0 / 30, 1.0), 0.85, 1));
        }
        setFixedSize(2 * kCell + 3, rows() * kCell + rows() - 1);
        setCursor(Qt::PointingHandCursor);
    }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        for (int i = 0; i < int(colors_.size()); i++)
            p.fillRect(cell(i), isEnabled() ? colors_[i] : colors_[i].darker(160));
    }
    void mousePressEvent(QMouseEvent *e) override
    {
        if (!isEnabled() || !onPick)
            return;
        for (int i = 0; i < int(colors_.size()); i++)
            if (cell(i).contains(e->position().toPoint()))
                onPick(colors_[i]);
    }

private:
    static constexpr int kCell = 16;
    int rows() const { return (int(colors_.size()) + 1) / 2; }
    QRect cell(int i) const { return QRect((i % 2) * (kCell + 3), (i / 2) * (kCell + 1), kCell, kCell); }
    std::vector<QColor> colors_;
};

// ---------------------------------------------------------------------------------------------
// StepSlider: aquasuite's 1-20 slider with its number box. 0 is "Unknown" (a device value
// that isn't one of the steps); the box shows it until a step is picked.

class StepSlider : public QWidget
{
public:
    std::function<void()> onChange;

    explicit StepSlider(QWidget *parent = nullptr) : QWidget(parent)
    {
        box_ = new QSpinBox;
        box_->setRange(0, 20);
        box_->setSpecialValueText(QStringLiteral("Unknown"));
        box_->setKeyboardTracking(false);
        slider_ = new QSlider(Qt::Horizontal);
        slider_->setRange(1, 20);
        slider_->setTickPosition(QSlider::TicksBelow);
        slider_->setTickInterval(1);
        auto *l = new QHBoxLayout(this);
        l->setContentsMargins(0, 0, 0, 0);
        l->addWidget(box_);
        l->addWidget(slider_, 1);
        QObject::connect(slider_, &QSlider::valueChanged, this, [this](int v) {
            if (syncing_)
                return;
            syncing_ = true;
            box_->setValue(v);
            box_->setMinimum(1); // a picked step can't go back to Unknown
            syncing_ = false;
            if (onChange)
                onChange();
        });
        QObject::connect(box_, &QSpinBox::valueChanged, this, [this](int v) {
            if (syncing_ || v == 0)
                return;
            syncing_ = true;
            slider_->setValue(v);
            box_->setMinimum(1);
            syncing_ = false;
            if (onChange)
                onChange();
        });
    }

    int value() const { return box_->value(); }
    void setValue(int v)
    {
        syncing_ = true;
        const bool known = v >= 1 && v <= 20;
        box_->setMinimum(known ? 1 : 0);
        box_->setValue(known ? v : 0);
        slider_->setValue(known ? v : 1);
        syncing_ = false;
    }

private:
    QSpinBox *box_ = nullptr;
    QSlider *slider_ = nullptr;
    bool syncing_ = false;
};

// ---------------------------------------------------------------------------------------------
// FadeCurve: the Farbwerk fading effect's brightness curve, like aquasuite's graph: eight
// points across the width, the ends fixed at 0 %, the six between dragged up and down
// (values 0..4095 = 0-100 %).

class FadeCurve : public QWidget
{
public:
    std::function<void()> onChange;

    explicit FadeCurve(QWidget *parent = nullptr) : QWidget(parent)
    {
        setMinimumHeight(150);
        setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
        setMouseTracking(true);
    }

    QSize sizeHint() const override { return {480, 170}; }

    void setPoints(const std::array<int, 6> &pts)
    {
        pts_ = pts;
        update();
    }
    const std::array<int, 6> &points() const { return pts_; }

protected:
    void paintEvent(QPaintEvent *) override
    {
        QPainter p(this);
        p.setRenderHint(QPainter::Antialiasing);
        const QPalette pal = palette();
        const QRectF a = area();
        const QColor grid = pal.color(QPalette::Mid);
        QFont f = font();
        if (f.pointSizeF() > 0)
            f.setPointSizeF(f.pointSizeF() * 0.8);
        p.setFont(f);
        const QFontMetrics fm(f);
        for (int pct : {0, 25, 50, 75, 100}) {
            const double y = a.bottom() - a.height() * pct / 100.0;
            p.setPen(QPen(grid, pct == 0 ? 1.5 : 0.6));
            p.drawLine(QPointF(a.left(), y), QPointF(a.right(), y));
            p.setPen(pal.color(QPalette::PlaceholderText));
            const QString t = QString::number(pct);
            p.drawText(QPointF(a.left() - 6 - fm.horizontalAdvance(t), y + fm.ascent() / 2.5), t);
        }
        QPolygonF line;
        for (int i = 0; i < 8; i++)
            line << pointAt(i);
        QPolygonF fill = line;
        fill << QPointF(a.right(), a.bottom()) << QPointF(a.left(), a.bottom());
        QColor fc = pal.color(QPalette::Highlight);
        fc.setAlphaF(0.55);
        p.setPen(Qt::NoPen);
        p.setBrush(fc);
        p.drawPolygon(fill);
        p.setPen(QPen(pal.color(QPalette::Highlight).lighter(130), 2));
        p.setBrush(Qt::NoBrush);
        p.drawPolyline(line);
        for (int i = 0; i < 8; i++) {
            const bool fixed = i == 0 || i == 7;
            p.setPen(Qt::NoPen);
            p.setBrush(fixed ? pal.color(QPalette::Mid) : (i - 1 == hover_ || i - 1 == drag_ ? pal.color(QPalette::Text)
                                                                                           : pal.color(QPalette::Light)));
            p.drawEllipse(pointAt(i), fixed ? 3.0 : 5.0, fixed ? 3.0 : 5.0);
        }
        if (drag_ >= 0 || hover_ >= 0) {
            const int i = drag_ >= 0 ? drag_ : hover_;
            const QString t = QStringLiteral("%1 %").arg(pts_[i] * 100.0 / 4095, 0, 'f', 1);
            const QPointF pt = pointAt(i + 1);
            p.setPen(pal.color(QPalette::Text));
            p.drawText(QPointF(pt.x() - fm.horizontalAdvance(t) / 2.0, pt.y() - 9), t);
        }
    }
    void mousePressEvent(QMouseEvent *e) override
    {
        drag_ = nearest(e->position());
        if (drag_ >= 0)
            moveTo(e->position().y());
    }
    void mouseMoveEvent(QMouseEvent *e) override
    {
        if (drag_ >= 0) {
            moveTo(e->position().y());
        } else {
            const int h = nearest(e->position());
            if (h != hover_) {
                hover_ = h;
                update();
            }
        }
    }
    void mouseReleaseEvent(QMouseEvent *) override
    {
        drag_ = -1;
        update();
    }
    void leaveEvent(QEvent *) override
    {
        hover_ = -1;
        update();
    }

private:
    QRectF area() const { return QRectF(30, 22, width() - 44, height() - 32); }
    QPointF pointAt(int i) const // i: 0..7, the ends included
    {
        const QRectF a = area();
        const double v = (i == 0 || i == 7) ? 0 : pts_[i - 1] / 4095.0;
        return {a.left() + a.width() * i / 7.0, a.bottom() - a.height() * v};
    }
    int nearest(const QPointF &pos) const // the movable point (0..5) under pos, or -1
    {
        for (int i = 0; i < 6; i++) {
            if (std::abs(pos.x() - pointAt(i + 1).x()) < area().width() / 14.0)
                return isEnabled() ? i : -1;
        }
        return -1;
    }
    void moveTo(double y)
    {
        const QRectF a = area();
        const int v = static_cast<int>(std::lround(std::clamp((a.bottom() - y) / a.height(), 0.0, 1.0) * 4095));
        if (v != pts_[drag_]) {
            pts_[drag_] = v;
            update();
            if (onChange)
                onChange();
        }
    }

    std::array<int, 6> pts_{};
    int drag_ = -1, hover_ = -1;
};

