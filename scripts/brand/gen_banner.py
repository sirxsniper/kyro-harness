# Kyro Code README banner as an animated SVG (CSS only, so GitHub plays it in
# an <img>). One shared banner, four ways to set KYRO and CODE together:
#   a  side by side: CODE in the same pixel font, smaller, on KYRO's baseline
#   b  stacked: CODE in the pixel font under KYRO, spaced to KYRO's width
#   c  prompt: "› code" typed under KYRO with a block cursor
#   d  badge: CODE in a chip at KYRO's top right
# Usage: python3 gen_banner.py <option> <out.svg>
import base64, math, sys

import os
FONTS = os.path.join(os.path.dirname(os.path.abspath(__file__)), 'fonts') + '/'
SANS = FONTS + 'geist-gyByhwUxId8gMEwcGFU.woff2'
MONO = FONTS + 'geistmono-or3nQ6H-1_WfwkMZI_qYFrcdmg.woff2'

LET = {
    'K': ['####....####', '####...####.', '#########...', '#########...', '####...####.', '####....####'],
    'Y': ['####....####', '.####..####.', '..########..', '....####....', '....####....', '....####....'],
    'R': ['###########.', '####....####', '####....####', '###########.', '####...####.', '####....####'],
    'O': ['.##########.', '####....####', '####....####', '####....####', '####....####', '.##########.'],
    'C': ['.##########.', '####....####', '####........', '####........', '####....####', '.##########.'],
    'D': ['##########..', '####....####', '####....####', '####....####', '####....####', '##########..'],
    'E': ['############', '####........', '#########...', '####........', '####........', '############'],
}
ACCENT, CYAN = (0x7F, 0xA5, 0xFF), (0x5E, 0xD3, 0xE0)


def mix(f):
    f = max(0.0, min(1.0, f))
    return '#%02X%02X%02X' % tuple(round(a + (b - a) * f) for a, b in zip(ACCENT, CYAN))


def h(x, y, z):  # a small deterministic hash in [0, 1)
    v = math.sin(x * 12.9898 + y * 78.233 + z * 37.719) * 43758.5453
    return v - math.floor(v)


def word(text, x0, y0, pw, ph, gap_q=4, letter_gap=None):
    """Quarter-pixel rects of text: (x, y, w, h, column fraction 0..1 within the word)."""
    out, cx = [], x0
    n = len(text)
    for i, ch in enumerate(text):
        for r, row in enumerate(LET[ch]):
            for c, v in enumerate(row):
                if v == '#':
                    out.append((cx + c * pw, y0 + r * ph, pw, ph))
        cx += 12 * pw + (letter_gap if letter_gap is not None else gap_q * pw)
    return out


def rects_svg(rs, p, x_from, x_to, t0, t1, cls):
    """The rects, coloured by their place on the shared gradient, each dropping
    in from a little dust offset at a delay from left to right."""
    s = []
    for k, (x, y, w, hh) in enumerate(rs):
        f = (x - x_from) / max(1, x_to - x_from)
        d = t0 + (t1 - t0) * f + h(x, y, 1) * 0.18
        dx = (h(x, y, 2) - 0.5) * 70
        dy = (h(x, y, 3) - 0.5) * 34
        s.append(f'<rect class="{p}-{cls}" x="{x:.2f}" y="{y:.2f}" width="{w + 0.35:.2f}" height="{hh + 0.35:.2f}" fill="{mix(f)}" style="--dx:{dx:.1f}px;--dy:{dy:.1f}px;animation-delay:{d:.2f}s"/>')
    return '\n'.join(s)


def runs(rs):
    """The rects merged into horizontal runs per row, for a seamless solid layer."""
    rows = {}
    for x, y, w, hh in rs:
        rows.setdefault((round(y, 2), round(hh, 2)), []).append((x, w))
    out = []
    for (y, hh), xs in rows.items():
        xs.sort()
        sx, ex = xs[0][0], xs[0][0] + xs[0][1]
        for x, w in xs[1:]:
            if x <= ex + 0.01:
                ex = max(ex, x + w)
            else:
                out.append((sx, y, ex - sx, hh)); sx, ex = x, x + w
        out.append((sx, y, ex - sx, hh))
    return out


def solid_svg(rs, p, x_from, x_to, at):
    g = (f'<linearGradient id="{p}-sg" x1="{x_from}" x2="{x_to}" gradientUnits="userSpaceOnUse">'
         f'<stop offset="0" stop-color="{mix(0)}"/><stop offset="1" stop-color="{mix(1)}"/></linearGradient>')
    r = ''.join(f'<rect x="{x:.2f}" y="{y:.2f}" width="{w:.2f}" height="{hh + 0.4:.2f}"/>' for x, y, w, hh in runs(rs))
    return g + f'<g class="{p}-solid" fill="url(#{p}-sg)" style="animation-delay:{at:.2f}s">{r}</g>'


def clip_svg(rs):
    return ''.join(f'<rect x="{x:.2f}" y="{y:.2f}" width="{w + 0.35:.2f}" height="{hh + 0.35:.2f}"/>' for x, y, w, hh in rs)


def b64(path):
    return base64.b64encode(open(path, 'rb').read()).decode()


def card(x, y, w, hgt):
    # The terminal card: the icons are drawn, not typed, so no font is needed for them.
    lx = x + 30
    ly = y + 20
    dots = ''.join(f'<circle cx="{x + 36 + i * 21}" cy="{ly + 6}" r="6" fill="#283358"/>' for i in range(3))
    L = lambda i: ly + 50 + i * 33.5
    ico = lambda i: lx + 4
    t = 'font-family="GM, ui-monospace, monospace" font-size="19"'
    rows = [
        f'<text x="{lx}" y="{L(0)}" {t} fill="#7FA5FF">›</text><text x="{lx + 26}" y="{L(0)}" {t} fill="#E8ECF6">fix the failing test</text>',
        f'<path d="M{ico(1)} {L(1) - 6} l6 -6 l6 6 l-6 6 z" fill="none" stroke="#7C88B0" stroke-width="1.6"/><text x="{lx + 26}" y="{L(1)}" {t} fill="#E8ECF6">Read <tspan fill="#7C88B0">parse.go</tspan></text>',
        f'<path d="M{ico(2)} {L(2) - 1} l2 -5 l7 -7 l3 3 l-7 7 z" fill="none" stroke="#7C88B0" stroke-width="1.5" stroke-linejoin="round"/><text x="{lx + 26}" y="{L(2)}" {t} fill="#E8ECF6">Edit <tspan fill="#7C88B0">parse.go · </tspan><tspan fill="#34C77B">+2</tspan> <tspan fill="#FF6B5E">-1</tspan></text>',
        f'<path d="M{ico(3)} {L(3) - 6} l4 4 l8 -9" fill="none" stroke="#34C77B" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><text x="{lx + 26}" y="{L(3)}" {t} fill="#E8ECF6">Verify <tspan fill="#7C88B0">2 checks passed</tspan></text>',
        f'<path d="M{ico(4)} {L(4) - 6} l4 4 l8 -9" fill="none" stroke="#34C77B" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/><text x="{lx + 26}" y="{L(4)}" {t} fill="#34C77B">Verified</text>',
    ]
    rule = f'<rect x="{lx}" y="{L(4) + 22}" width="{w - 60}" height="1" fill="#222D55"/>'
    foot = f'<text x="{lx}" y="{L(4) + 52}" font-family="GM, ui-monospace, monospace" font-size="14.5" fill="#7C88B0"><tspan fill="#7FA5FF">412 tok/s</tspan> · cache 98% · 6k / 524k</text>'
    return (f'<rect x="{x}" y="{y}" width="{w}" height="{hgt}" rx="26" fill="#080C20" fill-opacity="0.92" stroke="#222D55"/>'
            + dots + ''.join(rows) + rule + foot)


def build(opt):
    p = 'k' + opt
    extra_css, extra = '', ''
    card_x, card_w = 845, 485
    tag_y = 358
    if opt == 'a':
        pw, ph = 8.0, 17.7
        kx, ky = 118, 106
        k = word('KYRO', kx, ky, pw, ph)
        kw = 60 * pw
        cpw, cph = 4.0, 8.85
        cx = kx + kw + 26
        cy = ky + 6 * ph - 6 * cph
        c = word('CODE', cx, cy, cpw, cph)
        x_to = cx + 60 * cpw
        card_x, card_w = 930, 430
        letters = rects_svg(k, p, kx, x_to, 0.2, 1.2, 'p') + rects_svg(c, p, kx, x_to, 1.25, 1.85, 'q')
        allr = k + c
        band_y, band_h = ky - 30, 6 * ph + 60
    elif opt == 'b':
        pw, ph = 9.5, 21
        kx, ky = 127, 78
        k = word('KYRO', kx, ky, pw, ph)
        kw = 60 * pw
        cpw, cph = 4.75, 10.5
        lg = (kw - 4 * 12 * cpw) / 3
        cy = ky + 6 * ph + 26
        c = word('CODE', kx, cy, cpw, cph, letter_gap=lg)
        x_to = kx + kw
        letters = rects_svg(k, p, kx, x_to, 0.2, 1.2, 'p') + rects_svg(c, p, kx, x_to, 1.2, 1.9, 'q')
        allr = k + c
        band_y, band_h = ky - 30, 6 * ph + 6 * cph + 26 + 60
        tag_y = 372
    elif opt == 'c':
        pw, ph = 9.5, 21
        kx, ky = 127, 78
        k = word('KYRO', kx, ky, pw, ph)
        kw = 60 * pw
        x_to = kx + kw
        letters = rects_svg(k, p, kx, x_to, 0.2, 1.2, 'p')
        allr = k
        band_y, band_h = ky - 30, 6 * ph + 60
        # "› code" typed under KYRO, then a block cursor that blinks.
        fy = ky + 6 * ph + 62
        chars = ['›', ' ', 'c', 'o', 'd', 'e']
        cw = 0.6 * 50
        tsp = ''.join(f'<tspan class="{p}-t" style="animation-delay:{1.35 + i * 0.09:.2f}s">{ch}</tspan>' for i, ch in enumerate(chars))
        extra = (f'<linearGradient id="{p}-tg" x1="{kx}" x2="{kx + 7 * cw}" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#7FA5FF"/><stop offset="1" stop-color="#5ED3E0"/></linearGradient>'
                 f'<text x="{kx - 2}" y="{fy}" font-family="GM, ui-monospace, monospace" font-size="50" font-weight="500" fill="url(#{p}-tg)" xml:space="preserve">{tsp}</text>'
                 f'<rect class="{p}-cur" x="{kx - 2 + 6 * cw + 6}" y="{fy - 38}" width="24" height="44" fill="#5ED3E0"/>')
        extra_css = (f'.{p}-t{{opacity:0;animation:{p}-type .01s steps(1) both}}'
                     f'@keyframes {p}-type{{to{{opacity:1}}}}'
                     f'.{p}-cur{{opacity:0;animation:{p}-blink 1.1s steps(1) 1.95s infinite}}'
                     f'@keyframes {p}-blink{{0%{{opacity:1}}50%{{opacity:0}}100%{{opacity:1}}}}')
        tag_y = 372
    elif opt == 'e':  # d, with CODE written from top to bottom in a chip as tall as KYRO
        pw, ph = 9.5, 21
        kx, ky = 127, 92
        k = word('KYRO', kx, ky, pw, ph)
        kw = 60 * pw
        x_to = kx + kw
        letters = rects_svg(k, p, kx, x_to, 0.2, 1.2, 'p')
        allr = k
        band_y, band_h = ky - 30, 6 * ph + 60
        bw, bh = 56, 6 * ph
        bx, by = kx + kw + 24, ky
        per = 2 * (bw + bh)
        pitch = (bh - 18) / 4
        chars = ''.join(
            f'<text class="{p}-ch" x="{bx + bw / 2}" y="{by + 9 + pitch * i + pitch * 0.78:.1f}" text-anchor="middle" '
            f'font-family="GM, ui-monospace, monospace" font-size="28" font-weight="600" fill="#BFD2FF" '
            f'style="animation-delay:{1.55 + i * 0.12:.2f}s">{ch}</text>' for i, ch in enumerate('CODE'))
        extra = (f'<linearGradient id="{p}-bg" x1="0" y1="{by}" x2="0" y2="{by + bh}" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#7FA5FF"/><stop offset="1" stop-color="#5ED3E0"/></linearGradient>'
                 f'<g class="{p}-badge"><rect x="{bx}" y="{by}" width="{bw}" height="{bh}" rx="13" fill="#1E56F0" fill-opacity="0.16" stroke="url(#{p}-bg)" stroke-width="2"/>'
                 f'<rect class="{p}-run" x="{bx}" y="{by}" width="{bw}" height="{bh}" rx="13" fill="none" stroke="#E3F4FF" stroke-width="2.4" stroke-linecap="round" stroke-dasharray="46 {per}" pathLength="{per + 46}"/></g>'
                 + chars)
        extra_css = (f'.{p}-badge{{transform-box:fill-box;transform-origin:top;opacity:0;animation:{p}-grow .5s cubic-bezier(.3,1.3,.5,1) 1.3s both}}'
                     f'@keyframes {p}-grow{{from{{opacity:0;transform:scaleY(.15)}}to{{opacity:1;transform:scaleY(1)}}}}'
                     f'.{p}-ch{{opacity:0;animation:{p}-ch .25s ease-out both}}'
                     f'@keyframes {p}-ch{{from{{opacity:0;transform:translateY(-6px)}}to{{opacity:1;transform:translateY(0)}}}}'
                     f'.{p}-run{{stroke-dashoffset:{per + 46};animation:{p}-run 4.5s linear 2.3s infinite}}'
                     f'@keyframes {p}-run{{0%{{stroke-dashoffset:{per + 46}}}40%{{stroke-dashoffset:0}}100%{{stroke-dashoffset:0}}}}')
    else:  # d
        pw, ph = 9.5, 21
        kx, ky = 127, 92
        k = word('KYRO', kx, ky, pw, ph)
        kw = 60 * pw
        x_to = kx + kw
        letters = rects_svg(k, p, kx, x_to, 0.2, 1.2, 'p')
        allr = k
        band_y, band_h = ky - 30, 6 * ph + 60
        bx, by, bw, bh = kx + kw + 22, ky, 132, 48
        card_x, card_w = 885, 445
        per = 2 * (bw + bh)
        extra = (f'<linearGradient id="{p}-bg" x1="{bx}" x2="{bx + bw}" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="#7FA5FF"/><stop offset="1" stop-color="#5ED3E0"/></linearGradient>'
                 f'<g class="{p}-badge"><rect x="{bx}" y="{by}" width="{bw}" height="{bh}" rx="13" fill="#1E56F0" fill-opacity="0.16" stroke="url(#{p}-bg)" stroke-width="2"/>'
                 f'<rect class="{p}-run" x="{bx}" y="{by}" width="{bw}" height="{bh}" rx="13" fill="none" stroke="#E3F4FF" stroke-width="2.4" stroke-linecap="round" stroke-dasharray="46 {per}" pathLength="{per + 46}"/>'
                 f'<text x="{bx + bw / 2}" y="{by + 33}" text-anchor="middle" font-family="GM, ui-monospace, monospace" font-size="26" font-weight="600" letter-spacing="5" fill="#BFD2FF">CODE</text></g>')
        extra_css = (f'.{p}-badge{{transform-box:fill-box;transform-origin:center;opacity:0;animation:{p}-pop .55s cubic-bezier(.3,1.5,.5,1) 1.35s both}}'
                     f'@keyframes {p}-pop{{from{{opacity:0;transform:scale(.6)}}to{{opacity:1;transform:scale(1)}}}}'
                     f'.{p}-run{{stroke-dashoffset:{per + 46};animation:{p}-run 4.5s linear 2.2s infinite}}'
                     f'@keyframes {p}-run{{0%{{stroke-dashoffset:{per + 46}}}40%{{stroke-dashoffset:0}}100%{{stroke-dashoffset:0}}}}')

    css = (f'@font-face{{font-family:G;src:url(data:font/woff2;base64,{b64(SANS)}) format("woff2");font-weight:100 900}}'
           f'@font-face{{font-family:GM;src:url(data:font/woff2;base64,{b64(MONO)}) format("woff2");font-weight:100 900}}'
           f'.{p}-p,.{p}-q{{animation:{p}-in .9s cubic-bezier(.2,.8,.2,1) both}}'
           f'@keyframes {p}-in{{0%{{opacity:0;transform:translate(var(--dx),var(--dy))}}55%{{opacity:.75}}100%{{opacity:1;transform:translate(0,0)}}}}'
           f'.{p}-solid{{opacity:0;animation:{p}-solid .45s ease-out both}}'
           f'@keyframes {p}-solid{{to{{opacity:1}}}}'
           f'.{p}-dust{{animation:{p}-dust .3s ease-in 2.6s both}}'
           f'@keyframes {p}-dust{{to{{opacity:0}}}}'
           f'.{p}-band{{animation:{p}-band 6.5s ease-in-out 2.6s infinite both}}'
           f'@keyframes {p}-band{{0%{{transform:translateX(-360px)}}38%{{transform:translateX(1060px)}}100%{{transform:translateX(1060px)}}}}'
           + extra_css +
           f'@media (prefers-reduced-motion:reduce){{*{{animation:none!important;transform:none!important}}.{p}-solid{{opacity:1!important}}.{p}-dust{{opacity:0!important}}.{p}-t,.{p}-badge,.{p}-cur,.{p}-ch{{opacity:1!important}}}}')

    defs = (f'<radialGradient id="{p}-g1" cx="52%" cy="-8%" r="60%"><stop offset="0" stop-color="#254ECD" stop-opacity=".55"/><stop offset="1" stop-color="#254ECD" stop-opacity="0"/></radialGradient>'
            f'<radialGradient id="{p}-g2" cx="8%" cy="112%" r="50%"><stop offset="0" stop-color="#3C508C" stop-opacity=".30"/><stop offset="1" stop-color="#3C508C" stop-opacity="0"/></radialGradient>'
            f'<linearGradient id="{p}-g0" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#0A0F2C"/><stop offset="1" stop-color="#080C22"/></linearGradient>'
            f'<pattern id="{p}-grid" width="48" height="48" patternUnits="userSpaceOnUse"><path d="M48 0H0V48" fill="none" stroke="#7896FF" stroke-opacity=".06"/></pattern>'
            f'<radialGradient id="{p}-gm" cx="62%" cy="0%" r="55%"><stop offset="0" stop-color="#fff"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></radialGradient>'
            f'<mask id="{p}-mask"><rect width="1440" height="480" fill="url(#{p}-gm)"/></mask>'
            f'<clipPath id="{p}-round"><rect width="1440" height="480" rx="40"/></clipPath>'
            f'<clipPath id="{p}-clip">{clip_svg(allr)}</clipPath>'
            f'<linearGradient id="{p}-bandg" x1="0" x2="1"><stop offset="0" stop-color="#fff" stop-opacity="0"/><stop offset=".5" stop-color="#F2FBFF" stop-opacity=".62"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>')

    body = (f'<g clip-path="url(#{p}-round)"><rect width="1440" height="480" fill="url(#{p}-g0)"/><rect width="1440" height="480" fill="url(#{p}-g1)"/><rect width="1440" height="480" fill="url(#{p}-g2)"/>'
            f'<rect width="1440" height="480" fill="url(#{p}-grid)" mask="url(#{p}-mask)"/></g>'
            f'<rect x=".75" y=".75" width="1438.5" height="478.5" rx="40" fill="none" stroke="#607CD6" stroke-opacity=".28" stroke-width="1.5"/>'
            + solid_svg(allr, p, kx, x_to, 2.15)
            + f'<g class="{p}-dust">' + letters + '</g>'
            + f'<g clip-path="url(#{p}-clip)"><rect class="{p}-band" x="0" y="{band_y}" width="170" height="{band_h}" fill="url(#{p}-bandg)" transform="skewX(-18)"/></g>'
            + extra
            + f'<text x="112" y="{tag_y}" font-family="G, system-ui, sans-serif" font-size="30" font-weight="500" letter-spacing="-.3" fill="#F2F5FB">The terminal coding agent for any model.</text>'
            + f'<text x="112" y="{tag_y + 39}" font-family="G, system-ui, sans-serif" font-size="30" font-weight="400" letter-spacing="-.3" fill="#8E9BC4">Fast, careful, and done only when it\'s verified.</text>'
            + card(card_x, 96, card_w, 289))
    return (f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1440 480" width="1440" height="480" role="img" aria-label="Kyro Code: the terminal coding agent for any model">'
            f'<style>{css}</style><defs>{defs}</defs>{body}</svg>')


if __name__ == '__main__':
    open(sys.argv[2], 'w').write(build(sys.argv[1]))
