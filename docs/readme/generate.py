#!/usr/bin/env python3
"""Draws the README's pictures: banner.svg, stack.svg and architecture.svg.

Run `python3 docs/readme/generate.py` after changing it (standard library
only). Logos are embedded, because GitHub shows an SVG as an image and an
image may not load other files. Every picture has its own background, so it
reads the same in GitHub's light and dark themes.
"""

import re
from html import escape
from pathlib import Path

HERE = Path(__file__).parent
FONT = "-apple-system, 'Segoe UI', Helvetica, Arial, sans-serif"
INK, GREY, LINE = "#111827", "#5b6472", "#64748b"
_n = 0


def logo(name, cx, cy, size):
    """One logo, centred on cx, cy, inside a square of that size."""
    global _n
    _n += 1
    svg = (HERE / "logos" / f"{name}.svg").read_text()
    svg = svg[svg.index("<svg"):].strip()
    head, body = re.match(r"<svg([^>]*)>(.*)</svg>$", svg, re.S).groups()
    body = re.sub(r"<title>.*?</title>", "", body, flags=re.S)
    # Ids are shared by the whole picture, so each logo gets its own.
    for i in set(re.findall(r'\bid="([^"]+)"', body)):
        new = f"l{_n}-{i}"
        body = body.replace(f'id="{i}"', f'id="{new}"')
        body = body.replace(f"url(#{i})", f"url(#{new})").replace(f'href="#{i}"', f'href="#{new}"')
    box = re.search(r'viewBox="([^"]+)"', head).group(1)
    if name == "valkey":  # only its symbol: the word is too small to read
        box = "0 0 136 152"
    keep = " ".join(f'{k}="{v}"' for k, v in re.findall(r'\b(fill|style)="([^"]*)"', head))
    h = size / 2
    return (f'<svg x="{cx - h}" y="{cy - h}" width="{size}" height="{size}" '
            f'viewBox="{box}" {keep}>{body}</svg>')


def text(x, y, s, size=14, weight=400, fill=INK, anchor="middle"):
    return (f'<text x="{x}" y="{y}" font-size="{size}" font-weight="{weight}" '
            f'fill="{fill}" text-anchor="{anchor}">{escape(s)}</text>')


def rect(x, y, w, h, fill="#fff", stroke="#d5dbe3", r=10, dash=""):
    d = f' stroke-dasharray="{dash}"' if dash else ""
    return (f'<rect x="{x}" y="{y}" width="{w}" height="{h}" rx="{r}" fill="{fill}" '
            f'stroke="{stroke}" stroke-width="1.5"{d}/>')


def card(x, y, w, h, icons, title, *subs):
    """A box with logos on top, a title and small lines under it."""
    out = [rect(x, y, w, h)]
    cx, gap = x + w / 2, 44
    for i, name in enumerate(icons):
        out.append(logo(name, cx + (i - (len(icons) - 1) / 2) * gap, y + 30, 34))
    out.append(text(cx, y + 68, title, 15, 600))
    out += [text(cx, y + 86 + 16 * i, s, 12, fill=GREY) for i, s in enumerate(subs)]
    return "".join(out)


def icon(cx, cy, name, title, sub="", size=48):
    return (logo(name, cx, cy, size) + text(cx, cy + size / 2 + 18, title, 13, 600)
            + (text(cx, cy + size / 2 + 34, sub, 11.5, fill=GREY) if sub else ""))


def arrow(*pts, head=True, dash=""):
    p = " ".join(f"{x},{y}" for x, y in pts)
    return (f'<polyline points="{p}" fill="none" stroke="{LINE}" stroke-width="2"'
            + (' marker-end="url(#head)"' if head else "")
            + (f' stroke-dasharray="{dash}"' if dash else "") + "/>")


def picture(name, w, h, title, parts, bg="#ffffff"):
    (HERE / f"{name}.svg").write_text(
        f'<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" '
        f'width="{w}" height="{h}" viewBox="0 0 {w} {h}" font-family="{FONT}" role="img">'
        f"<title>{escape(title)}</title><defs>"
        f'<marker id="head" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" '
        f'orient="auto"><path d="M0 0 10 5 0 10z" fill="{LINE}"/></marker>'
        '<linearGradient id="sky" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#cfe6fb"/>'
        '<stop offset=".55" stop-color="#f6fafe"/><stop offset="1" stop-color="#fde8d8"/></linearGradient>'
        f'</defs><rect width="{w}" height="{h}" rx="16" fill="{bg}"/>' + "\n".join(parts) + "</svg>\n")


def banner():
    # The mark from web/src/components/ui/logo.tsx.
    mark = "".join(f'<path d="{d}"/>' for d in (
        "M1.4 4h4.2l4.3 16H5.7z", "M8.2 20h2L13 9h-2z", "M11 9h4.2L18 20h-4.2z", "M16 20h2L22.6 4h-2z"))
    picture("banner", 1200, 260, "Writ", [
        f'<g transform="translate(462 62) scale(4.6)" fill="{INK}">{mark}<circle cx="25" cy="18.4" r="1.6"/></g>',
        f'<text x="594" y="154" font-family="\'Times New Roman\', Times, serif" font-size="104" '
        f'fill="{INK}" letter-spacing="-1">Writ</text>',
        text(600, 212, "The bilingual CRM for organisations in Canada", 22, fill="#374151"),
    ], bg="url(#sky)")


def stack():
    rows = [
        ("Web", [("nextjs", "Next.js"), ("react", "React"), ("typescript", "TypeScript"), ("tailwind", "Tailwind CSS")]),
        ("API and data", [("go", "Go"), ("postgresql", "PostgreSQL"), ("valkey", "Redis / Valkey"), ("openapi", "OpenAPI")]),
        ("Infrastructure", [("aws-cloud", "AWS"), ("terraform", "Terraform"), ("docker", "Docker"), ("github-actions", "GitHub Actions")]),
        ("Services", [("zitadel", "Zitadel"), ("vercel", "Vercel"), ("stripe", "Stripe"), ("meta", "Meta")]),
    ]
    parts = []
    for r, (label, items) in enumerate(rows):
        y = 60 + r * 100
        parts.append(text(40, y + 6, label, 17, 600, anchor="start"))
        for c, (name, title) in enumerate(items):
            x = 220 + c * 245
            parts += [rect(x, y - 36, 225, 72), logo(name, x + 42, y, 52 if name in ("stripe", "go") else 40), text(x + 78, y + 6, title, 17, 500, anchor="start")]
    picture("stack", 1200, 420, "Technology Writ is built with", parts, bg="#f4f7fb")


def architecture():
    p = []
    # Regions, from the outside in.
    p += [rect(290, 40, 840, 930, "#fff", "#242f3e", 12), logo("aws-cloud", 310, 60, 40),
          text(342, 67, "AWS, ca-central-1 (Canada)", 16, 600, anchor="start")]
    p += [rect(315, 96, 790, 590, "#fbf8ff", "#8c4fff", 8), logo("aws-vpc", 331, 112, 32),
          text(356, 118, "VPC", 14, 600, "#6b2fd9", "start")]
    p += [rect(335, 138, 750, 130, "#f1f8ec", "#7aa116", 6),
          text(1073, 158, "Public subnets", 13, 600, "#5a780f", "end")]
    p += [rect(335, 286, 750, 382, "#eef7fb", "#00a4a6", 6),
          text(664, 306, "Private subnets", 13, 600, "#007c7e", "start")]
    p += [rect(355, 318, 710, 166, "none", "#ed7100", 6, "6 4"),
          text(664, 339, "ECS cluster on Fargate", 13, 600, "#b85600", "start")]

    p += [rect(315, 704, 790, 122, "#f8fafc", "#cbd5e1", 8)]
    p += [rect(315, 838, 790, 116, "#f8fafc", "#cbd5e1", 8)]

    # Outside, left: people, the web app, delivery.
    p += [rect(30, 165, 210, 80), text(135, 201, "Browser", 15, 600),
          text(135, 222, "team members and the public", 12, fill=GREY)]
    p += [card(30, 330, 210, 112, ["nextjs", "vercel"], "Web app", "Next.js on Vercel", "calls the API for the user")]
    p += [card(30, 834, 210, 112, ["github", "github-actions"], "GitHub Actions", "tests, builds the image,", "migrates and deploys")]

    # Arrows under the nodes.
    p += [arrow((135, 245), (135, 329)), arrow((240, 205), (393, 205)),
          arrow((240, 386), (265, 386), (265, 206), head=False)]
    p += [arrow((447, 205), (510, 205)),
          arrow((540, 262), (540, 300), head=False), arrow((540, 300), (450, 300), (450, 349)),
          arrow((540, 300), (625, 300), (625, 349))]
    p += [arrow((450, 460), (450, 513)), arrow((610, 460), (610, 513)),
          arrow((665, 460), (665, 496), (770, 496), (770, 513)), arrow((810, 460), (810, 513))]
    p += [arrow((545, 405), (531, 405))]
    p += [arrow((985, 318), (985, 262)), arrow((1012, 205), (1169, 205))]
    p += [arrow((887, 730), (887, 405), (881, 405))]
    p += [arrow((240, 890), (393, 890))]

    # Edge.
    p += [icon(420, 190, "aws-waf", "WAF", "firewall"), icon(540, 190, "aws-elb", "Load balancer", "HTTPS"),
          icon(985, 190, "aws-nat", "NAT", "way out")]
    # Tasks.
    p += [card(370, 350, 160, 110, ["zitadel"], "Zitadel", "sign-in and MFA"),
          card(545, 350, 160, 110, ["aws-fargate", "go"], "API", "Go, all business logic"),
          card(720, 350, 160, 110, ["aws-fargate", "go"], "Worker", "River background jobs"),
          card(895, 350, 160, 110, ["aws-fargate", "go"], "One-off tasks", "migrate, daily purge")]
    # Data.
    p += [card(370, 515, 160, 118, ["aws-rds", "postgresql"], "Zitadel database", "RDS PostgreSQL", "accounts, sign-ins"),
          card(545, 515, 160, 118, ["aws-elasticache", "valkey"], "Redis", "ElastiCache, Valkey", "rate limits only"),
          card(720, 515, 160, 118, ["aws-rds", "postgresql"], "Writ database", "RDS PostgreSQL 18", "data and job queue")]

    # Regional services.
    y = 757
    for a, b in ((420, 575), (575, 730), (730, 887)):
        p.append(arrow((a + 26, y), (b - 27, y)))
    p += [arrow((1047 - 25, y), (967 + 27, y)), arrow((967 - 25, y), (887 + 27, y))]
    p += [icon(420, y, "aws-s3", "S3", "files"), icon(575, y, "aws-guardduty", "GuardDuty", "malware scan"),
          icon(730, y, "aws-eventbridge", "EventBridge", "scan results"), icon(887, y, "aws-sqs", "SQS", "to the worker"),
          icon(967, y, "aws-sns", "SNS", "events"), icon(1047, y, "aws-ses", "SES", "email")]
    y = 888
    p += [icon(420, y, "aws-ecr", "ECR", "images"), icon(575, y, "aws-secrets-manager", "Secrets Manager", "keys, passwords"),
          icon(730, y, "aws-cloudwatch", "CloudWatch", "logs, alarms"), icon(887, y, "aws-sns", "SNS", "alarm emails"),
          icon(1020, y, "aws-eventbridge", "Scheduler", "purge, office hours")]

    # Outside, right.
    p += [rect(1170, 138, 200, 440, "#f8fafc", "#cbd5e1", 10),
          text(1270, 164, "Outside services", 14, 600),
          card(1185, 180, 170, 112, ["meta"], "Meta", "Facebook and", "Instagram"),
          card(1185, 306, 170, 112, ["stripe"], "Stripe", "subscriptions and", "customers' payments"),
          rect(1185, 432, 170, 70), text(1270, 462, "Webhook endpoints", 14, 600),
          text(1270, 482, "that customers add", 12, fill=GREY),
          text(1270, 532, "Meta and Stripe also send", 12, fill=GREY),
          text(1270, 549, "signed webhooks back", 12, fill=GREY),
          text(1270, 566, "to the API", 12, fill=GREY)]
    picture("architecture", 1400, 1000, "Writ's architecture: browser and web app, through a firewall and load "
            "balancer, to Zitadel, the API and the worker on AWS", p, bg="#f4f7fb")


banner()
stack()
architecture()
