# Third-party notices

Radex Paie & RH is proprietary software, © 2026 Radex. Tous droits réservés.
It includes the open-source components listed below. Each component remains
under its own licence; nothing in the Radex licence restricts the rights those
licences grant for the component itself. Full licence texts ship with each
source module / package and are available at the URLs given.

*Radex Paie & RH est un logiciel propriétaire de Radex. Les composants open
source ci-dessous restent soumis à leur propre licence.*

## Summary

### Bundled database

| Component | Licence | URL |
| --- | --- | --- |
| PostgreSQL 17 (server binaries) | PostgreSQL License | https://www.postgresql.org/about/licence/ |
| zonky embedded-postgres-binaries (packaging of the PostgreSQL binaries) | Apache-2.0 | https://github.com/zonkyio/embedded-postgres-binaries |

The PostgreSQL binaries may contain third-party libraries (for example zlib,
OpenSSL, ICU or libxml2 depending on the platform build); each keeps its own
licence, whose text is distributed with the upstream binaries.

### Go modules (desktop application)

| Module | Licence | URL |
| --- | --- | --- |
| github.com/wailsapp/wails/v2 | MIT | https://github.com/wailsapp/wails |
| github.com/wailsapp/go-webview2 | MIT | https://github.com/wailsapp/go-webview2 |
| github.com/jackc/pgx/v5 (+ pgpassfile, pgservicefile, puddle) | MIT | https://github.com/jackc/pgx |
| github.com/ulikunitz/xz | BSD-3-Clause | https://github.com/ulikunitz/xz |
| codeberg.org/go-pdf/fpdf | MIT | https://codeberg.org/go-pdf/fpdf |
| github.com/coder/websocket | ISC | https://github.com/coder/websocket |
| github.com/quic-go/quic-go, github.com/quic-go/qpack (HTTP/3) | MIT | https://github.com/quic-go/quic-go |
| golang.org/x/crypto, x/image, x/net, x/sys, x/text, x/sync, x/time | BSD-3-Clause | https://go.googlesource.com/ |
| golang.zx2c4.com/wireguard (wireguard-go) | MIT | https://git.zx2c4.com/wireguard-go |
| golang.zx2c4.com/wintun (Go bindings) | MIT | https://git.zx2c4.com/wintun-go |
| gvisor.dev/gvisor (netstack) | Apache-2.0 | https://gvisor.dev/ |
| modernc.org/sqlite, modernc.org/libc, mathutil, memory | BSD-3-Clause | https://gitlab.com/cznic/sqlite |
| SQLite (translated by modernc.org/sqlite) | Public domain | https://sqlite.org/copyright.html |
| github.com/labstack/echo/v4, labstack/gommon | MIT | https://github.com/labstack/echo |
| github.com/google/uuid | BSD-3-Clause | https://github.com/google/uuid |
| github.com/google/btree | Apache-2.0 | https://github.com/google/btree |
| github.com/gorilla/websocket | BSD-2-Clause | https://github.com/gorilla/websocket |
| github.com/godbus/dbus/v5 | BSD-2-Clause | https://github.com/godbus/dbus |
| github.com/go-ole/go-ole | MIT | https://github.com/go-ole/go-ole |
| github.com/jchv/go-winloader | ISC | https://github.com/jchv/go-winloader |
| github.com/pkg/browser, github.com/pkg/errors | BSD-2-Clause | https://github.com/pkg |
| github.com/remyoudompheng/bigfft | BSD-3-Clause | https://github.com/remyoudompheng/bigfft |
| github.com/tkrajina/go-reflector | Apache-2.0 | https://github.com/tkrajina/go-reflector |
| git.sr.ht/~jackmordaunt/go-toast/v2 | MIT | https://git.sr.ht/~jackmordaunt/go-toast |
| bep/debounce, dustin/go-humanize, leaanthony/{go-ansi-parser,gosod,slicer,u}, mattn/{go-colorable,go-isatty}, ncruces/go-strftime, rivo/uniseg, samber/lo, valyala/{bytebufferpool,fasttemplate}, wailsapp/mimetype | MIT | https://pkg.go.dev/ |

### JavaScript packages (application interface)

| Package | Licence | URL |
| --- | --- | --- |
| React, React DOM | MIT | https://react.dev/ |
| TipTap (@tiptap/core, react, starter-kit, extensions, pm) | MIT | https://tiptap.dev/ |
| ProseMirror (prosemirror-*) | MIT | https://prosemirror.net/ |
| pdfjs-dist (pdf.js) | Apache-2.0 | https://github.com/mozilla/pdf.js |
| pdf-lib | MIT | https://pdf-lib.js.org/ |
| docx-preview | Apache-2.0 | https://github.com/VolodymyrBaydalka/docxjs |
| JSZip (used by docx-preview) | MIT (dual MIT / GPL-3.0, used under MIT) | https://stuk.github.io/jszip/ |
| pako | MIT and Zlib | https://github.com/nodeca/pako |
| html2canvas | MIT | https://html2canvas.hertzen.com/ |
| rembg-webgpu | RemBG Attribution License (MIT-compatible) | https://www.rembg.com/ |
| @huggingface/transformers (transformers.js) | Apache-2.0 | https://github.com/huggingface/transformers.js |
| onnxruntime-web | MIT | https://github.com/microsoft/onnxruntime |
| protobufjs | BSD-3-Clause | https://github.com/protobufjs/protobuf.js |
| flatbuffers, long | Apache-2.0 | https://github.com/google/flatbuffers |
| Other transitive packages (tslib 0BSD, semver/inherits/guid-typescript ISC, remaining MIT) | as stated in each package | https://www.npmjs.com/ |

### Fonts

| Font | Licence | URL |
| --- | --- | --- |
| Inter (variable, latin + latin-ext subsets, via @fontsource-variable/inter 5.3.2) | SIL Open Font License 1.1 | https://github.com/rsms/inter |

The OFL text is shipped in `frontend/src/assets/fonts/OFL.txt`.

## Component details

### go-zkteco

The read-only ZKTeco TCP attendance adapter in `internal/attendance/device.go`
is adapted from [farizfadian/go-zkteco](https://github.com/farizfadian/go-zkteco),
revision `36209a7dfc0d34e0448309af295581bcd2b77001`.

MIT License

Copyright (c) 2025 Fariz Fadian

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

### wireguard-go

The optional userspace-only tunnel in `internal/pointerservice` uses
[wireguard-go](https://git.zx2c4.com/wireguard-go), copyright WireGuard LLC.
The project is distributed under the MIT License. Its full license text is
available with the source module and at the upstream repository. Radex Paie & RH
does not install or load a kernel WireGuard driver.

### gVisor netstack

wireguard-go's userspace network stack depends on
[gVisor](https://gvisor.dev/), copyright The gVisor Authors. gVisor is
distributed under the Apache License 2.0. Its license and notices are
available from the upstream project and the corresponding Go module.

### rembg-webgpu

The optional AI cutout step on the signature page uses
[rembg-webgpu](https://github.com/Remove-Background-ai/rembg-webgpu) by
rembg.com, distributed under the RemBG Attribution License (MIT-compatible),
copyright © 2025 Marwen. Attribution required by that licence:
"Background Removal Library provided by www.rembg.com".
The model weights (~45 MB) are downloaded on first use and cached locally;
no document or signature ever leaves the machine.

### pdfjs-dist, pdf-lib, docx-preview, html2canvas

Document rendering and signing on the signature page use
[pdf.js](https://github.com/mozilla/pdf.js) (Apache-2.0),
[pdf-lib](https://github.com/Hopding/pdf-lib) (MIT),
[docx-preview](https://github.com/VolodymyrBaydalka/docxjs) (Apache-2.0) and
[html2canvas](https://github.com/niklasvh/html2canvas) (MIT). All processing
is local to the embedded webview.

### go-pdf/fpdf, golang.org/x/image

HR documents and payslips are generated as PDF in `internal/hrdocs` with
[go-pdf/fpdf](https://codeberg.org/go-pdf/fpdf) (MIT License, copyright The
Go-PDF authors, derived from gofpdf by Kurt Jung). Text uses the PDF base-14
fonts (Helvetica, Times, Courier) in Windows-1252 encoding, so no font file is
embedded. Logos are resized with [golang.org/x/image](https://pkg.go.dev/golang.org/x/image)
(BSD-3-Clause, copyright The Go Authors). Full license texts are available with
the source modules.
