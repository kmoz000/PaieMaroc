# Branding sources — Radex Paie & RH

- `radex-logo.svg` — the Radex logo (1024x1024 tile), unmodified.
- `appicon.svg` — app icon: the Radex logo plus the « Paie & RH » mini-app badge
  (bottom-right circle, payslip-with-person glyph). Used for sizes above 48 px.
- `appicon-small.svg` — simplified variant (larger badge, bolder glyph) used for
  sizes of 48 px and below.

## Regenerating the icons

From `paie-maroc/` (needs `magick` and `npm ci` done in `e2e/` for playwright-core
and its headless Chromium):

```sh
node scripts/make-icons.mjs                       # from the files above
node scripts/make-icons.mjs new-icon.svg [small.svg]   # from another SVG/PNG
```

With a custom icon and no small variant, the custom icon is used for every size.
The script writes `build/appicon.png` (macOS icon grid, Wails builds the .icns from
it; also used by the Linux .deb), `build/windows/icon.ico`, the MSIX assets in
`build/windows/msix/Assets/`, and the frontend logos
`frontend/src/assets/paie-maroc-hr-logo{,-white}.png` (favicon, sidebar, boot and
login screens).

For a new Radex logo, recompose `appicon.svg` and `appicon-small.svg` by replacing
the content of their `<g id="radex-logo">` group with the new logo's markup
(1024x1024 viewBox), then run the script.
