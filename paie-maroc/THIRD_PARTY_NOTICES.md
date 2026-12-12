# Third-party notices

## go-zkteco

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

## wireguard-go

The optional userspace-only tunnel in `internal/pointerservice` uses
[wireguard-go](https://git.zx2c4.com/wireguard-go), copyright WireGuard LLC.
The project is distributed under the MIT License. Its full license text is
available with the source module and at the upstream repository. Radex Paie & RH
does not install or load a kernel WireGuard driver.

## gVisor netstack

wireguard-go's userspace network stack depends on
[gVisor](https://gvisor.dev/), copyright The gVisor Authors. gVisor is
distributed under the Apache License 2.0. Its license and notices are
available from the upstream project and the corresponding Go module.

## rembg-webgpu

The optional AI cutout step on the signature page uses
[rembg-webgpu](https://github.com/Remove-Background-ai/rembg-webgpu) by
rembg.com, distributed under the RemBG Attribution License (MIT-compatible).
The model weights (~45 MB) are downloaded on first use and cached locally;
no document or signature ever leaves the machine.

## pdfjs-dist, pdf-lib, docx-preview, html2canvas

Document rendering and signing on the signature page use
[pdf.js](https://github.com/mozilla/pdf.js) (Apache-2.0),
[pdf-lib](https://github.com/Hopding/pdf-lib) (MIT),
[docx-preview](https://github.com/VolodymyrBaydalka/docxjs) (Apache-2.0) and
[html2canvas](https://github.com/niklasvh/html2canvas) (MIT). All processing
is local to the embedded webview.

## go-pdf/fpdf, golang.org/x/image

HR documents and payslips are generated as PDF in `internal/hrdocs` with
[go-pdf/fpdf](https://codeberg.org/go-pdf/fpdf) (MIT License, copyright The
Go-PDF authors, derived from gofpdf by Kurt Jung). Text uses the PDF base-14
fonts (Helvetica, Times, Courier) in Windows-1252 encoding, so no font file is
embedded. Logos are resized with [golang.org/x/image](https://pkg.go.dev/golang.org/x/image)
(BSD-3-Clause, copyright The Go Authors). Full license texts are available with
the source modules.
