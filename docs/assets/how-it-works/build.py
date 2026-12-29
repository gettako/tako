"""Build the hand-drawn "How it works" animation for the README.

Usage: python3 build.py <out-dir>

Writes how-it-works-light.gif and how-it-works-dark.gif. Needs cairosvg, ffmpeg and the Caveat
font (SIL OFL 1.1, https://github.com/google/fonts/tree/main/ofl/caveat) installed where
fontconfig can find it. Every frame is drawn from code, so a change here and a rebuild is all an
edit takes.
"""

import math, os, random, shutil, subprocess, sys, tempfile
import cairosvg

OUT = sys.argv[1]
W, H = 960, 500
SCALE = 0.84  # output width 806 px, fits GitHub's README column
FPS = 15
BOIL = 3  # frames per hand-drawn variant; three variants cycle ("line boil")
HAND = "Caveat"

# Colors from the docs theme (docs/style.css: --tk-page, --tk-fg, --tk-fg-muted, --tk-branch,
# --tk-tint) so the animation sits on the docs page and the README without a visible box.
# The mark keeps its brand colors (Paper and Night in tako/ of gettako/brand).
THEMES = {
    "light": dict(
        bg="#ffffff",
        ink="#1d293d",
        muted="#4f5d73",
        accent="#c25a3c",
        fill="#ffffff",
        soft="#eef2f6",
        arch="#1d293d",
    ),
    "dark": dict(
        bg="#111a2c",
        ink="#f1f5f9",
        muted="#a3b0c4",
        accent="#e8805f",
        fill="#1a2438",
        soft="#1f2a40",
        arch="#f1f5f9",
    ),
}

# ------------------------------------------------------------------ timeline (seconds)
S1, S2, S3, END = 0.0, 3.2, 8.4, 12.4


def clamp(v, a=0.0, b=1.0):
    return max(a, min(b, v))


def prog(t, a, b):
    return clamp((t - a) / (b - a))


def ease(p):
    return p * p * (3 - 2 * p)


def lerp(a, b, p):
    return a + (b - a) * p


def fade(t, a, b, c, d):
    return ease(prog(t, a, b)) * (1 - ease(prog(t, c, d)))


# ------------------------------------------------------------------ hand-drawn pen
class Pen:
    def __init__(self, seed):
        self.r = random.Random(seed)

    def j(self, a=1.6):
        return self.r.uniform(-a, a)

    def _path(self, d, col, w, p, dash, op=1.0):
        da = ' stroke-dasharray="9 8"' if dash else ""
        return (
            f'<path d="{d}" fill="none" stroke="{col}" stroke-width="{w if p == 0 else w * 0.6:.1f}" '
            f'stroke-linecap="round" stroke-linejoin="round" opacity="{(1 if p == 0 else 0.5) * op:.2f}"{da}/>'
        )

    def line(self, x1, y1, x2, y2, col, w=2.2, passes=2, dash=False, op=1.0):
        out = ""
        for p in range(passes):
            mx, my = (x1 + x2) / 2 + self.j(2.5), (y1 + y2) / 2 + self.j(2.5)
            d = f"M{x1 + self.j():.1f} {y1 + self.j():.1f} Q{mx:.1f} {my:.1f} {x2 + self.j():.1f} {y2 + self.j():.1f}"
            out += self._path(d, col, w, p, dash, op)
        return out

    def curve(self, pts, col, w=2.2, dash=False, passes=2):
        out = ""
        for p in range(passes):
            q = [(x + self.j(), y + self.j()) for x, y in pts]
            d = f"M{q[0][0]:.1f} {q[0][1]:.1f} C" + " ".join(
                f"{x:.1f} {y:.1f}" for x, y in q[1:]
            )
            out += self._path(d, col, w, p, dash)
        return out

    def head(self, x, y, ang, col, w=2.2, s=12):
        a1, a2 = ang + math.radians(150), ang - math.radians(150)
        return self.line(
            x, y, x + s * math.cos(a1), y + s * math.sin(a1), col, w, 1
        ) + self.line(x, y, x + s * math.cos(a2), y + s * math.sin(a2), col, w, 1)

    def arrow(self, x1, y1, x2, y2, col, w=1.8, dash=False):
        return self.line(x1, y1, x2, y2, col, w, dash=dash) + self.head(
            x2, y2, math.atan2(y2 - y1, x2 - x1), col, w
        )

    def rect(self, x, y, w, h, col, fill=None, sw=2.2, dash=False, o=5):
        s = (
            f'<path d="M{x + 3} {y + 2} L{x + w - 2} {y + 3} L{x + w + 1} {y + h - 2} L{x + 2} {y + h + 1} Z" fill="{fill}"/>'
            if fill
            else ""
        )
        return (
            s
            + self.line(x - o, y, x + w + o, y, col, sw, dash=dash)
            + self.line(x + w, y - o, x + w, y + h + o, col, sw, dash=dash)
            + self.line(x + w + o, y + h, x - o, y + h, col, sw, dash=dash)
            + self.line(x, y + h + o, x, y - o, col, sw, dash=dash)
        )

    def ellipse(
        self,
        cx,
        cy,
        rx,
        ry,
        col,
        sw=2.2,
        fill="none",
        start=0.0,
        end=2 * math.pi,
        passes=2,
    ):
        out = ""
        for p in range(passes):
            n = 14
            pts = [
                (
                    cx + (rx + self.j(1.2)) * math.cos(lerp(start, end, i / n)),
                    cy + (ry + self.j(0.8)) * math.sin(lerp(start, end, i / n)),
                )
                for i in range(n + 1)
            ]
            d = f"M{pts[0][0]:.1f} {pts[0][1]:.1f} " + " ".join(
                f"L{x:.1f} {y:.1f}" for x, y in pts[1:]
            )
            if p == 0 and fill != "none":
                out += f'<path d="{d}" fill="{fill}"/>'
            out += self._path(d, col, sw, p, False)
        return out

    def circle(self, cx, cy, r, col, sw=2.2, fill="none"):
        return self.ellipse(cx, cy, r, r, col, sw, fill)


def text(x, y, s, col, size=26, anchor="middle", weight=500, op=1.0):
    if op <= 0:
        return ""
    return (
        f'<text x="{x:.1f}" y="{y:.1f}" font-family="{HAND}" font-size="{size}" font-weight="{weight}" '
        f'fill="{col}" text-anchor="{anchor}" opacity="{op:.2f}">{s}</text>'
    )


def group(op, inner):
    return f'<g opacity="{op:.2f}">{inner}</g>' if op > 0 else ""


# ------------------------------------------------------------------ cast
def person(pen, x, y, t, r=14):
    s = pen.circle(x, y - 2 * r + 2, r, t["ink"], fill=t["fill"])
    s += pen.curve(
        [
            (x - 2 * r + 2, y + r + 4),
            (x - 2 * r + 4, y - 6),
            (x + 2 * r - 4, y - 6),
            (x + 2 * r - 2, y + r + 4),
        ],
        t["ink"],
    )
    s += pen.line(x - r * 0.4, y - 2 * r, x - r * 0.35, y - 2 * r + 1, t["ink"], 3, 1)
    s += pen.line(x + r * 0.35, y - 2 * r, x + r * 0.4, y - 2 * r + 1, t["ink"], 3, 1)
    return s


def you(pen, x, y, t):
    s = person(pen, x, y, t)
    s += pen.rect(x - 24, y + 22, 48, 26, t["ink"], fill=t["fill"], sw=1.8)
    s += pen.line(x - 32, y + 50, x + 32, y + 50, t["ink"], 2.2)
    return s + text(x, y + 82, "you", t["muted"], 24)


def tako_mark(x, y, size, t, variant, op=1.0, muted=False):
    """The Tako mark (arch + two arms), with a small wobble per variant."""
    k = size / 27.5
    rot = (-1.5, 0.8, 1.6)[variant % 3]
    arch = t["muted"] if muted else t["arch"]
    arms = t["muted"] if muted else t["accent"]
    st = 'fill="none" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round"'
    return (
        f'<g opacity="{op:.2f}" transform="translate({x} {y}) rotate({rot}) scale({k:.3f}) translate(-16 -16)">'
        f'<path d="M12 16v8a4 4 0 0 1-8 0" {st} stroke="{arms}"/><path d="M20 16v8a4 4 0 0 0 8 0" {st} stroke="{arms}"/>'
        f'<path d="M8 22V12a8 8 0 0 1 16 0v10" {st} stroke="{arch}"/></g>'
    )


def bubble(pen, x, y, s, t, hot=False, op=1.0):
    if op <= 0:
        return ""
    w = 13 * len(s) + 24
    col = t["accent"] if hot else t["ink"]
    out = pen.rect(x, y, w, 38, col, fill=t["fill"], sw=2)
    out += pen.line(x + 18, y + 38, x + 8, y + 52, col, 2, 1) + pen.line(
        x + 8, y + 52, x + 32, y + 38, col, 2, 1
    )
    out += text(x + w / 2, y + 27, s, col, 26)
    return group(op, out)


def envelope(pen, x, y, t, hot=False):
    col = t["accent"] if hot else t["ink"]
    s = pen.rect(x - 16, y - 11, 32, 22, col, fill=t["fill"], sw=2)
    return (
        s
        + pen.line(x - 16, y - 11, x, y + 2, col, 1.6, 1)
        + pen.line(x, y + 2, x + 16, y - 11, col, 1.6, 1)
    )


def container(pen, x, y, t, lit=False, dash=False):
    col = t["accent"] if lit else t["ink"]
    s = pen.rect(x, y, 46, 34, col, fill=t["fill"], sw=2, dash=dash)
    for i in range(2):
        s += pen.line(
            x + 9,
            y + 12 + i * 10,
            x + 37,
            y + 12 + i * 10,
            t["accent"] if lit else t["muted"],
            1.6,
            1,
        )
    return s


def padlock(pen, x, y, t, op):
    s = pen.curve(
        [(x - 6, y - 2), (x - 7, y - 15), (x + 7, y - 15), (x + 6, y - 2)],
        t["accent"],
        2.2,
        passes=1,
    )
    s += pen.rect(x - 10, y - 2, 20, 15, t["accent"], fill=t["fill"], sw=2, o=1)
    return group(op, s + text(x + 16, y + 11, "mTLS", t["accent"], 22, "start", 700))


def tick(pen, x, y, col):
    return pen.line(x, y, x + 6, y + 7, col, 2.6, 1) + pen.line(
        x + 6, y + 7, x + 18, y - 8, col, 2.6, 1
    )


def along(p, legs):
    """Position along straight legs [(x1,y1,x2,y2),...] for overall progress p, by length."""
    lens = [math.hypot(c - a, d - b) for a, b, c, d in legs]
    dist = p * sum(lens)
    for (a, b, c, d), L in zip(legs, lens):
        if dist <= L:
            q = clamp(dist / L)
            return lerp(a, c, q), lerp(b, d, q)
        dist -= L
    return legs[-1][2], legs[-1][3]


# ------------------------------------------------------------------ layout
MX, MY, MW, MH = 180, 122, 230, 208  # master frame
NODES = [95, 300]  # top of node 1 and node 2 frames
NX, NW, NH = 560, 240, 150
SLOT_B, SLOT_C = 585, 645  # container slots inside a node
SERVER_OUT = [(390, 246), (390, 262)]


def agent_in(ny):
    return (575, ny + 38)


def traefik_in(ny):
    return (791, ny + 38)


def visitor_xy(ny):
    return (900, ny + 60)


HTTPS = (110, 192, 196, 168)


# ------------------------------------------------------------------ one frame
def frame(t, th, variant):
    pen = Pen(variant)  # static drawing boils through a few variants
    dyn = Pen(100 + variant)  # moving parts
    s = f'<svg xmlns="http://www.w3.org/2000/svg" width="{W}" height="{H}" viewBox="0 0 {W} {H}"><rect width="{W}" height="{H}" fill="{th["bg"]}"/>'

    scene = 1 if t < S2 else 2 if t < S3 else 3
    cap = {
        1: ("1", "Agents dial out to the master"),
        2: ("2", "Deploy from one console"),
        3: ("3", "Master down? Apps keep serving"),
    }[scene]
    t0 = {1: S1, 2: S2, 3: S3}[scene]
    t1 = {1: S2, 2: S3, 3: END}[scene]
    lt = t - t0
    cap_op = fade(t, t0, t0 + 0.3, t1 - 0.25, t1)
    s += text(40, 50, cap[0], th["accent"], 30, "start", 700, cap_op)
    s += text(70, 50, cap[1], th["ink"], 32, "start", 600, cap_op)

    sleep = fade(lt, 0.1, 0.4, 3.4, 3.7) if scene == 3 else 0.0
    asleep = sleep > 0.5
    mcol = th["muted"] if asleep else th["ink"]

    # you
    s += you(pen, 75, 205, th)
    s += pen.arrow(*HTTPS, th["muted"]) + text(150, 166, "HTTPS", th["muted"], 20)

    # master
    s += pen.rect(MX, MY, MW, MH, mcol, sw=2.4, dash=asleep)
    s += tako_mark(232, 102, 28, th, variant, muted=asleep) + text(
        258, 112, "Master", mcol, 30, "start", 700
    )
    s += pen.rect(200, 140, 190, 46, mcol, fill=th["fill"], dash=asleep) + text(
        295, 172, "Console", mcol, 28
    )
    s += pen.rect(290, 226, 100, 50, mcol, fill=th["fill"], dash=asleep) + text(
        340, 260, "Server", mcol, 28
    )
    s += pen.arrow(340, 188, 340, 222, th["muted"])
    s += pen.ellipse(235, 274, 30, 9, mcol, fill=th["fill"], start=0, end=math.pi)
    s += f'<rect x="205" y="234" width="60" height="40" fill="{th["fill"]}"/>'
    s += pen.line(205, 234, 205, 274, mcol, 2.2) + pen.line(
        265, 234, 265, 274, mcol, 2.2
    )
    s += pen.ellipse(235, 234, 30, 9, mcol, fill=th["fill"])
    s += text(235, 306, "SQLite", mcol, 24)
    s += pen.arrow(288, 251, 270, 251, th["muted"], 1.6)
    if scene == 3 and 0.4 < lt < 3.4:
        for i, (dx, dy, sz) in enumerate(
            ((420, 130, 20), (436, 112, 24), (454, 92, 28))
        ):
            ph = (lt * 0.9 + i * 0.33) % 1.0
            s += text(
                dx + ph * 6,
                dy - ph * 8,
                "z",
                th["muted"],
                sz,
                op=math.sin(ph * math.pi),
            )

    # nodes
    for n, ny in enumerate(NODES):
        s += pen.rect(NX, ny, NW, NH, th["ink"], sw=2.4)
        s += text(NX + 4, ny - 12, f"node {n + 1}", th["muted"], 24, "start", 600)
        s += pen.rect(575, ny + 18, 90, 40, th["ink"], fill=th["fill"]) + text(
            620, ny + 47, "Agent", th["ink"], 26
        )
        s += pen.rect(697, ny + 18, 90, 40, th["ink"], fill=th["fill"]) + text(
            742, ny + 47, "Traefik", th["ink"], 26
        )
        s += text(752, ny + 106, "Docker", th["muted"], 24)
        s += pen.arrow(730, ny + 62, 690, ny + 76, th["muted"], 1.6)
        # gRPC line, dialed out by the agent: arrowhead at the master
        sx, sy = SERVER_OUT[n]
        ax, ay = agent_in(ny)
        s += pen.arrow(ax, ay, sx, sy, th["muted"], 1.8, dash=asleep)
        # visitors
        vx, vy = visitor_xy(ny)
        s += person(pen, vx, vy, th, r=11)
        s += pen.arrow(vx - 28, ny + 40, 794, ny + 38, th["muted"], 1.6)
    s += text(900, 278, "visitors", th["muted"], 24)

    # node 2 app, node 1 app (moves during a deploy)
    lit = [0.0, 0.0]
    app1_x, app1_op, new_x, new_op, new_dash = SLOT_B, 1.0, None, 0.0, True

    # scene 1: agents dial out
    if scene == 1:
        for n, ny in enumerate(NODES):
            ax, ay = agent_in(ny)
            sx, sy = SERVER_OUT[n]
            p = ease(prog(lt, 0.2 + n * 0.35, 1.1 + n * 0.35))
            if p > 0:
                ex, ey = lerp(ax, sx, p), lerp(ay, sy, p)
                s += dyn.line(ax, ay, ex, ey, th["accent"], 3, 1)
                if p >= 1:
                    s += dyn.head(
                        sx, sy, math.atan2(sy - ay, sx - ax), th["accent"], 2.6
                    )
            s += padlock(
                dyn,
                lerp(ax, sx, 0.5) - 10,
                lerp(ay, sy, 0.5) + (26 if n == 0 else -26),
                th,
                fade(lt, 1.2 + n * 0.35, 1.5 + n * 0.35, 2.85, 3.15),
            )
        s += text(
            728,
            280,
            "no SSH",
            th["accent"],
            24,
            weight=700,
            op=fade(lt, 1.9, 2.2, 2.85, 3.15),
        )

    # scene 2: a deploy
    if scene == 2:
        ny = NODES[0]
        s += bubble(dyn, 30, 96, "Deploy", th, op=fade(lt, 0.1, 0.3, 1.0, 1.3))
        ax, ay = agent_in(ny)
        legs = [
            HTTPS,
            (300, 188, 330, 226),
            (SERVER_OUT[0][0], SERVER_OUT[0][1], ax, ay),
        ]
        p_env = prog(lt, 0.4, 2.0)
        if 0 < p_env < 1:
            x, y = along(ease(p_env), legs)
            s += envelope(dyn, x, y, th, hot=True)
        s += text(
            800,
            ny - 12,
            "build",
            th["accent"],
            24,
            "end",
            700,
            op=fade(lt, 2.0, 2.2, 2.85, 3.0),
        )
        new_x = SLOT_C
        new_op = ease(prog(lt, 2.1, 2.5))
        new_dash = lt < 3.0
        hc = fade(lt, 3.0, 3.15, 3.75, 3.9)
        s += group(
            hc,
            text(776, ny - 12, "health check", th["accent"], 24, "end", 700)
            + tick(dyn, 782, ny - 22, th["accent"]),
        )
        app1_op = 1 - ease(prog(lt, 3.3, 3.6))
        slide = ease(prog(lt, 3.6, 4.0))
        new_x = lerp(SLOT_C, SLOT_B, slide)
        s += text(
            800,
            ny - 12,
            "live",
            th["accent"],
            26,
            "end",
            700,
            op=fade(lt, 3.9, 4.05, 4.9, 5.1),
        )
        if lt >= 3.6:
            app1_op = 0.0
        p_v = prog(lt, 4.0, 4.8)
        if 0 < p_v < 1:
            vx, vy = visitor_xy(ny)
            x, y = along(
                ease(p_v),
                [
                    (vx - 30, ny + 40, 792, ny + 38),
                    (735, ny + 62, SLOT_B + 23, ny + 92),
                ],
            )
            s += envelope(dyn, x, y, th)
        lit[0] = fade(lt, 4.7, 4.8, 5.0, 5.2)

    # scene 3: master down, nodes keep serving
    if scene == 3:
        for n, ny in enumerate(NODES):
            vx, vy = visitor_xy(ny)
            p_v = prog(lt, 0.5 + n * 0.4, 1.5 + n * 0.4)
            if 0 < p_v < 1:
                x, y = along(
                    ease(p_v),
                    [
                        (vx - 30, ny + 40, 792, ny + 38),
                        (735, ny + 62, SLOT_B + 23, ny + 92),
                    ],
                )
                s += envelope(dyn, x, y, th)
            lit[n] = fade(lt, 1.4 + n * 0.4, 1.5 + n * 0.4, 3.1, 3.4)
            s += text(
                800,
                ny - 12,
                "still serving",
                th["accent"],
                24,
                "end",
                700,
                op=fade(lt, 1.5 + n * 0.4, 1.7 + n * 0.4, 3.1, 3.4),
            )

    s += group(app1_op, container(pen, app1_x, NODES[0] + 80, th, lit=lit[0] > 0.5))
    if new_x is not None and new_op > 0:
        s += group(
            new_op,
            container(
                dyn,
                new_x,
                NODES[0] + 80,
                th,
                lit=new_dash or lit[0] > 0.5,
                dash=new_dash,
            ),
        )
    s += container(pen, SLOT_B, NODES[1] + 80, th, lit=lit[1] > 0.5)
    return s + "</svg>"


# ------------------------------------------------------------------ render
def build(theme, path):
    tmp = tempfile.mkdtemp(prefix="tako-hiw-")
    try:
        n = int(END * FPS)
        for i in range(n):
            svg = frame(i / FPS, THEMES[theme], (i // BOIL) % 3)
            cairosvg.svg2png(
                bytestring=svg.encode(),
                write_to=os.path.join(tmp, f"f{i:04d}.png"),
                output_width=int(W * SCALE),
                output_height=int(H * SCALE),
            )
        pal = os.path.join(tmp, "palette.png")
        inp = ["-framerate", str(FPS), "-i", os.path.join(tmp, "f%04d.png")]
        subprocess.run(
            [
                "ffmpeg",
                "-v",
                "error",
                "-y",
                *inp,
                "-vf",
                "palettegen=max_colors=32:stats_mode=full",
                pal,
            ],
            check=True,
        )
        subprocess.run(
            [
                "ffmpeg",
                "-v",
                "error",
                "-y",
                *inp,
                "-i",
                pal,
                "-lavfi",
                "paletteuse=dither=none:diff_mode=rectangle",
                "-loop",
                "0",
                path,
            ],
            check=True,
        )
    finally:
        shutil.rmtree(tmp)


if __name__ == "__main__":
    os.makedirs(OUT, exist_ok=True)
    for theme in THEMES:
        build(theme, os.path.join(OUT, f"how-it-works-{theme}.gif"))
        print(
            theme,
            os.path.getsize(os.path.join(OUT, f"how-it-works-{theme}.gif")),
            "bytes",
        )
