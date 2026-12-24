# paie.radex.ma: design notes

Planning record for the site design (awwwards method, scaled to a product site).

## Brief

- Subject: Radex Paie & RH, a free Moroccan payroll and HR desktop app (Windows, macOS, Linux):
  CNSS e-BDS, IR, livre de paie, bank transfers (SIMT 500, ISO 20022), multi-site sync, payslips
  printed two per A4 sheet.
- Audience: Moroccan SMEs, hotels and tourism, accountants and HR teams.
- Job: get the app downloaded; get contacts (demo, data migration, support).
- Language: French. Constraints: custom Node build, Cloudflare Worker, strict CSP (self only),
  no cookies, no third-party assets except Turnstile on /contact/.
- Brand rules carried over from the app: no decorative icons, no layout shift, never a label plus
  a placeholder, text at least 12 px, buttons never wrap.

## Concepts

| | Idea | Anchor | Signature | O / F / Fe / P |
|---|---|---|---|---|
| A. Material: « Deux par page » | The site is set like the app's printed sheet: two payslips per A4, split by the dashed cut line; information sits in the bulletin's label and amount grid | the app prints payslips two per A4 sheet with a dashed cut line (hrdocs `RenderPayslipsPDF`, `cutLine`) | the real sheet, rendered by the app's own PDF engine, separates along its cut line | 4 / 5 / 5 / 2 |
| B. Process: the payroll month | Scrolling crosses one payroll month, from the navette on day 1 to the closing on day 30 | the monthly cycle and its reversible closing | a day counter and a closing stamp | 3 / 4 / 4 / 3 |
| C. Place: zellige (previous site) | Moroccan craft ornaments frame the product | Morocco | star lattices, arches | 2 / 3 / 5 / 4 |

Pick A: it rests on a fact no other payroll product shares in this form, it gives the type and
grid rules (rubric rows, right-aligned tabular amounts, totals boxes), and it is cheap to build
well with CSS. From B: the home's product tour follows the order of the month. C is retired (it
was also the "cream, serif, terracotta" default).

## Concept card

```
Idea:        Radex Paie & RH, printed: the site reads like the sheet the app prints, two bulletins per A4, cut along the dotted line.
Metaphor:    the A4 payslip sheet: rubric rows, amounts in tabular figures, a NET À PAYER box, the cut line.
Signature:   hero: the real A4 sheet (PDF engine output, demo data) parts along its cut line on load and widens with scroll (CSS scroll timeline; static split as fallback).
Emotion:     exact, calm, official; "this is the document I hand my staff".
Motion verb: tear off along the perforation: clip from a horizontal line, short and straight (180 to 420 ms).
Screenshot:  the two bulletins of one sheet pulled apart, the dashed line between them, the headline beside.
```

## System

- Palette (light, "papier"): ground `#ffffff`, band `#eef1f2` (the bulletin's grey header rows),
  ink `#0f1a14`, muted `#4b5952`, line `#d3dad6`, cut `#8f9692` (the PDF's grey 150), accent
  `#02522a` (Radex green). Dark ("carbone"): ground `#0b1310`, band `#121e19`, ink `#e8efeb`,
  muted `#a3b4ab`, line `#24332c`, accent `#76f982`.
- Type: Instrument Sans (Google, OFL), variable width 75 to 100 and weight 400 to 700,
  self-hosted woff2. Display at width 80, weight 640, tracking -0.035em, leading 0.96. Amounts
  always `tabular-nums`. Body 17 px / 1.55. Labels 13 px, weight 600, sentence case (no tracked
  uppercase eyebrows).
- Grid: 12 columns, wrap 1280 px, gutter clamp(16, 2vw, 28). Text hangs from column 1 and
  column 7. Section rhythm: hero tight, tour airy (sticky rows), ledger normal, guarantees tight,
  finale full.
- Shape: radius 3 px everywhere (paper). Hairlines 1 px; dashed only for the cut line.
- Motion: one ease `cubic-bezier(.2,.7,.1,1)`. Hover on primary targets: fill floods from the
  left (buttons), the dashed underline runs (nav, index rows). Page change: cross-document view
  transition (old sheet lifts, new one slides in, 280 ms). Everything off under reduced motion.
- Idle: a short solid stroke runs along the hero's cut line (7 s loop, CSS). The rest of the page
  is still at rest on purpose: a product site; hovers and the signature carry the life.

## Composition (home)

```
[hero: split frame]        H1 + lead + CTAs (cols 1-6) | real A4 sheet cut in two (cols 7-12)
[cumuls strip]             4 facts as the bulletin's "Cumuls" row: label above value
[tour: sticky rows]        6 steps of the month; each row's screenshot sticks and the next stacks over it
[ledger: data]             cotisations as bulletin rubric rows (code, désignation, taux), IR barème
[guarantees: statement]    8 guarantees as a two-column definition list, always visible
[sage: asymmetric pair]    statement left, 4 migration steps right
[articles: index list]     category, title, reading time; dashed underline runs on hover
[finale: totals box]       "Licence · NET À PAYER 0,00 MAD" + download and contact
```

Inner pages share the page head (breadcrumb, H1, lead, dashed cut line). The 404 is a blank
sheet: header and cut line printed, nothing on either half.

## Genericness test

- A generic model would keep a dashboard screenshot in a laptop frame as the hero: replaced by
  the printed sheet the app actually produces.
- Generic feature cards with icons: replaced by rubric rows and a definition list, no icons.
- Generic pricing card: replaced by the NET À PAYER box at 0,00 MAD (the app is free).

## Technical decisions

- No GSAP or Lenis: CSS scroll-driven animations, CSS view transitions and one small script
  keep the home under its 500 KB budget and the CSP at `'self'`. No scroll listeners.
- GL: none (does not fit a document concept).
