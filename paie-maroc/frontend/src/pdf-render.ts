// pdf.js with its worker, loaded on demand (the library is large).
//
// The legacy build on purpose: the modern build calls very recent built-ins
// (Math.sumPrecise, Map.prototype.getOrInsertComputed, Uint8Array.fromBase64)
// with no polyfill. The desktop app runs in the SYSTEM webview (WKWebView =
// the Safari of the installed macOS, WebView2 on Windows), not in the recent
// Chromium of the tests, so an older Mac would fail to render any PDF. The
// legacy build ships core-js polyfills for those calls. Every PDF preview of
// the app goes through this module (native-webview.test.ts checks it).
import { GlobalWorkerOptions, getDocument } from "pdfjs-dist/legacy/build/pdf.mjs";
import pdfWorkerUrl from "pdfjs-dist/legacy/build/pdf.worker.min.mjs?url";

GlobalWorkerOptions.workerSrc = pdfWorkerUrl;

export { getDocument };
