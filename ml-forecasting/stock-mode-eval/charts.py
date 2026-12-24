"""Two figures built only from the published table."""
import csv
from pathlib import Path
from xml.sax.saxutils import escape

DOC = Path(__file__).resolve().parents[2]/"docs/ai/stock-mode/evaluation"
with (DOC/"strata.csv").open(encoding="utf8") as f:
    table = {(r["delay"], r["arm"]): r for r in csv.DictReader(f)}

ink, muted, grid = "#162f43", "#506479", "#dce4e8"
colors = {"G1": "#00766b", "S2": "#bc511c", "G0": "#61718a", "GT": "#355ab6", "M1": "#775193"}
def label(x, y, s, size=16, color=ink, bold=False, anchor="start"):
    return (f'<text x="{x}" y="{y}" fill="{color}" font-size="{size}" text-anchor="{anchor}"'
            f' font-weight="{700 if bold else 400}">{escape(s)}</text>')


def line(x, y, x2, y2, color=grid):
    return f'<path d="M{x} {y} L{x2} {y2}" stroke="{color}" fill="none"/>'


def figure(path, title, subtitle, body, h):
    data = ['<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="%d" viewBox="0 0 1000 %d">' % (h, h),
            f'<title>{escape(title)}</title><rect width="100%" height="100%" fill="white"/>',
            '<g font-family="Segoe UI, Arial, sans-serif">', label(35, 44, title, 25, ink, True),
            label(35, 75, subtitle, 16, muted), *body, "</g></svg>"]
    (DOC/path).write_text("\n".join(data)+"\n", encoding="utf8")


def num(v, digits=3):
    return f"{v:.{digits}f}".replace(".", ",")


def delay():
    body = []
    keys = ["G0", "G1", "S2", "GT"]
    for a, x, desc in zip(keys, [35, 273, 500, 751], ["cố định 5 phút", "biết trễ nền", "riêng, tự chuyển", "G1 có tự chuyển"]):
        body.extend([f'<rect x="{x}" y="104" width="15" height="15" fill="{colors[a]}"/>',
                     label(x+22, 117, f"{a} · {desc}", 16, colors[a], True)])
    for i, (key, text) in enumerate([("30", "30 giây"), ("300", "5 phút"), ("3600", "1 giờ"), ("30+outage", "30 giây + sự cố")]):
        y = 145+i*127
        body.extend([line(35, y, 965, y), label(35, y+68, text, 17, ink, True)])
        for j, a in enumerate(keys):
            value = float(table[key, a]["score_r3"])
            w, top = value*349, y+15+j*26
            body.append(f'<rect x="225" y="{top}" width="{w}" height="16" rx="2" fill="{colors[a]}"/>')
            body.append(label(215, top+14, a, 15, colors[a], True, "end"))
            body.append(label(234+w, top+14, num(value), 15, ink, a == "G1"))
    body.append(label(35, 679, "Mỗi nhóm gồm 24 lượt phát lại cùng kỳ H&M. G0 và G1 trùng nhau ở 5 phút theo thiết kế.", 15, muted))
    figure("delay.svg", "Ở mức trễ một giờ, luôn chia và tự chuyển có điểm thấp hơn G1",
           "Thiệt hại trên 1.000 chiếc yêu cầu · k = 5, r = 3 · Thanh ngắn hơn là tốt hơn", body, 704)


def frontier():
    body = []
    for i in range(6):
        x = 104+155*i
        body.extend([line(x, 138, x, 527), label(x, 550, num(i*.05, 2), 15, muted, False, "middle")])
    for i in range(6):
        y = 527-75*i
        body.extend([line(104, y, 927, y), label(95, y+6, num(.1*i, 1), 15, muted, False, "end")])
    body.append(label(52, 115, "Giao hụt so với S0 trên 1.000 chiếc yêu cầu", 16, muted, True))
    body.append(label(927, 586, "Nhận vượt trên 1.000 chiếc yêu cầu", 16, muted, True, "end"))
    positions = {"S2": (16, -1), "GT": (-137, -66), "G1": (-2, -114), "M1": (35, -50),
                 "G0": (16, -47), "S0": (-25, -95), "R2": (21, -3), "R3": (-12, -71)}
    for a, (dx, dy) in positions.items():
        row = table["all", a]
        x = 104+3100*1000*int(row["over"])/int(row["request"])
        y = 527-750*1000*(int(table["all", "S0"]["delivered"])-int(row["delivered"]))/int(row["request"])
        c = colors.get(a, muted)
        body.extend([line(x, y, x+dx, y+dy, c), f'<circle cx="{x}" cy="{y}" r="6" fill="{c}"/>',
                     label(x+dx+(5 if dx >= 0 else -5), y+dy-4, a, 18, c, True, "start" if dx >= 0 else "end")])
    body.append(label(36, 624, "S0 luôn dùng chung. S2 luôn chia và tự chuyển. GT cho phép tự chuyển khi G1 chọn chia.", 15, muted))
    figure("tradeoff.svg", "S2 loại được bán vượt nhưng giao ít hơn G1",
           "Trung bình 24 điều kiện × 4 seed · Gần góc dưới bên trái hơn là tốt hơn trên cả hai chỉ tiêu", body, 648)


if __name__ == "__main__":
    delay()
    frontier()
