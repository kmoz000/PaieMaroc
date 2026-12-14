//go:build windows

// winctl: minimal remote screen + input for the Windows test PC.
//
// Runs inside the interactive desktop session it controls, listens on
// 127.0.0.1 only (reach it through an SSH tunnel), and requires the token on
// every request (header "X-Token" or ?token=). Endpoints:
//
//	GET  /shot?format=png|jpeg&q=80&width=1280&b64=1   screenshot of the primary screen
//	GET  /info                                          screen size, cursor position
//	POST /move   {"x":10,"y":20}
//	POST /click  {"x":10,"y":20,"button":"left|right|middle","double":false}
//	POST /scroll {"x":10,"y":20,"delta":-3}             wheel notches (negative = down)
//	POST /type   {"text":"Bonjour"}                     Unicode text
//	POST /key    {"keys":"ctrl+k"}                      combination, e.g. "enter", "alt+f4", "ctrl+shift+s"
//	POST /quit
//
// Coordinates are physical pixels of the primary screen (the process is
// DPI-aware), the same pixels as a full-size screenshot.
package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procSetProcessDPIAware     = user32.NewProc("SetProcessDPIAware")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procSetCursorPos           = user32.NewProc("SetCursorPos")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSendInput              = user32.NewProc("SendInput")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
)

const (
	smCxScreen = 0
	smCyScreen = 1
	srcCopy    = 0x00CC0020
	captureBlt = 0x40000000

	inputMouse    = 0
	inputKeyboard = 1

	mouseLeftDown   = 0x0002
	mouseLeftUp     = 0x0004
	mouseRightDown  = 0x0008
	mouseRightUp    = 0x0010
	mouseMiddleDown = 0x0020
	mouseMiddleUp   = 0x0040
	mouseWheel      = 0x0800

	keyUp       = 0x0002
	keyUnicode  = 0x0004
	keyExtended = 0x0001
)

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// INPUT (amd64): type + padding + 32-byte union.
type input struct {
	Type uint32
	_    uint32
	Data [32]byte
}

type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_         uint32
	Extra     uintptr
}

type keybdInput struct {
	Vk, Scan uint16
	Flags    uint32
	Time     uint32
	_        uint32
	Extra    uintptr
}

func screenSize() (int, int) {
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	h, _, _ := procGetSystemMetrics.Call(smCyScreen)
	return int(w), int(h)
}

// capture copies the primary screen into an RGBA image (GDI BitBlt).
func capture() (*image.RGBA, error) {
	w, h := screenSize()
	if w <= 0 || h <= 0 {
		return nil, errors.New("écran introuvable (session sans bureau ?)")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("GetDC a échoué")
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("CreateCompatibleDC a échoué")
	}
	defer procDeleteDC.Call(mem)
	bmp, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	if bmp == 0 {
		return nil, errors.New("CreateCompatibleBitmap a échoué")
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(mem, bmp)
	defer procSelectObject.Call(mem, old)
	if ok, _, err := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, 0, 0, srcCopy|captureBlt); ok == 0 {
		return nil, fmt.Errorf("BitBlt: %v", err)
	}
	header := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	header.Size = uint32(unsafe.Sizeof(header))
	// BITMAPINFO = header + one (unused for 32 bpp) colour entry.
	info := make([]byte, unsafe.Sizeof(header)+4)
	*(*bitmapInfoHeader)(unsafe.Pointer(&info[0])) = header
	pixels := make([]byte, w*h*4)
	if lines, _, err := procGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&pixels[0])),
		uintptr(unsafe.Pointer(&info[0])), 0); lines == 0 {
		return nil, fmt.Errorf("GetDIBits: %v", err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(pixels); i += 4 { // BGRA -> RGBA, opaque
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], 255
	}
	return img, nil
}

// scale returns a box-filtered copy of src with the given width.
func scale(src *image.RGBA, width int) *image.RGBA {
	b := src.Bounds()
	if width <= 0 || width >= b.Dx() {
		return src
	}
	height := b.Dy() * width / b.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		y0, y1 := y*b.Dy()/height, (y+1)*b.Dy()/height
		for x := 0; x < width; x++ {
			x0, x1 := x*b.Dx()/width, (x+1)*b.Dx()/width
			var r, g, bl, n int
			for sy := y0; sy < y1; sy++ {
				row := sy * src.Stride
				for sx := x0; sx < x1; sx++ {
					p := row + sx*4
					r += int(src.Pix[p])
					g += int(src.Pix[p+1])
					bl += int(src.Pix[p+2])
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			q := y*dst.Stride + x*4
			dst.Pix[q], dst.Pix[q+1], dst.Pix[q+2], dst.Pix[q+3] = uint8(r/n), uint8(g/n), uint8(bl/n), 255
		}
	}
	return dst
}

func sendInputs(inputs []input) error {
	if len(inputs) == 0 {
		return nil
	}
	n, _, err := procSendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if int(n) != len(inputs) {
		return fmt.Errorf("SendInput: %d/%d (%v) — bureau verrouillé ou fenêtre élevée ?", n, len(inputs), err)
	}
	return nil
}

func mouse(flags uint32, data int32) input {
	in := input{Type: inputMouse}
	*(*mouseInput)(unsafe.Pointer(&in.Data[0])) = mouseInput{Flags: flags, MouseData: uint32(data)}
	return in
}

func key(vk, scan uint16, flags uint32) input {
	in := input{Type: inputKeyboard}
	*(*keybdInput)(unsafe.Pointer(&in.Data[0])) = keybdInput{Vk: vk, Scan: scan, Flags: flags}
	return in
}

func moveTo(x, y int) error {
	if ok, _, err := procSetCursorPos.Call(uintptr(x), uintptr(y)); ok == 0 {
		return fmt.Errorf("SetCursorPos: %v", err)
	}
	return nil
}

func click(x, y int, button string, double bool) error {
	if err := moveTo(x, y); err != nil {
		return err
	}
	down, up := uint32(mouseLeftDown), uint32(mouseLeftUp)
	switch button {
	case "right":
		down, up = mouseRightDown, mouseRightUp
	case "middle":
		down, up = mouseMiddleDown, mouseMiddleUp
	}
	seq := []input{mouse(down, 0), mouse(up, 0)}
	if double {
		seq = append(seq, mouse(down, 0), mouse(up, 0))
	}
	return sendInputs(seq)
}

func typeText(text string) error {
	var seq []input
	for _, unit := range utf16.Encode([]rune(text)) {
		if unit == '\n' {
			seq = append(seq, key(0x0D, 0, 0), key(0x0D, 0, keyUp))
			continue
		}
		seq = append(seq, key(0, unit, keyUnicode), key(0, unit, keyUnicode|keyUp))
	}
	return sendInputs(seq)
}

var named = map[string]uint16{
	"enter": 0x0D, "return": 0x0D, "tab": 0x09, "esc": 0x1B, "escape": 0x1B, "space": 0x20,
	"backspace": 0x08, "delete": 0x2E, "del": 0x2E, "insert": 0x2D, "home": 0x24, "end": 0x23,
	"pageup": 0x21, "pagedown": 0x22, "up": 0x26, "down": 0x28, "left": 0x25, "right": 0x27,
	"ctrl": 0x11, "control": 0x11, "shift": 0x10, "alt": 0x12, "win": 0x5B, "menu": 0x5D,
	"printscreen": 0x2C,
}

// extended keys need KEYEVENTF_EXTENDEDKEY to be the navigation keys, not the keypad.
var extended = map[uint16]bool{0x2E: true, 0x2D: true, 0x24: true, 0x23: true, 0x21: true, 0x22: true,
	0x26: true, 0x28: true, 0x25: true, 0x27: true, 0x5B: true, 0x5D: true}

func vkOf(name string) (uint16, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if vk, ok := named[name]; ok {
		return vk, nil
	}
	if len(name) >= 2 && name[0] == 'f' {
		if n, err := strconv.Atoi(name[1:]); err == nil && n >= 1 && n <= 24 {
			return uint16(0x70 + n - 1), nil
		}
	}
	if len(name) == 1 {
		c := strings.ToUpper(name)[0]
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			return uint16(c), nil
		}
	}
	return 0, fmt.Errorf("touche inconnue: %q", name)
}

func pressKeys(combo string) error {
	parts := strings.Split(combo, "+")
	vks := make([]uint16, 0, len(parts))
	for _, part := range parts {
		vk, err := vkOf(part)
		if err != nil {
			return err
		}
		vks = append(vks, vk)
	}
	var seq []input
	for _, vk := range vks {
		flags := uint32(0)
		if extended[vk] {
			flags |= keyExtended
		}
		seq = append(seq, key(vk, 0, flags))
	}
	for i := len(vks) - 1; i >= 0; i-- {
		flags := uint32(keyUp)
		if extended[vks[i]] {
			flags |= keyExtended
		}
		seq = append(seq, key(vks[i], 0, flags))
	}
	return sendInputs(seq)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:47801", "listen address (keep it on 127.0.0.1)")
	token := flag.String("token", os.Getenv("WINCTL_TOKEN"), "required token (or WINCTL_TOKEN)")
	idle := flag.Duration("idle", 3*time.Hour, "exit after this long without a request")
	flag.Parse()
	if len(*token) < 16 {
		log.Fatal("winctl: -token (16+ caractères) requis")
	}
	if host, _, err := net.SplitHostPort(*addr); err != nil || (host != "127.0.0.1" && host != "localhost") {
		log.Fatal("winctl: n'écoute que sur 127.0.0.1 (passez par un tunnel SSH)")
	}
	procSetProcessDPIAware.Call()

	var mu sync.Mutex // one input/capture at a time
	last := time.Now()
	var lastMu sync.Mutex
	touch := func() { lastMu.Lock(); last = time.Now(); lastMu.Unlock() }

	mux := http.NewServeMux()
	auth := func(h func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			got := r.Header.Get("X-Token")
			if got == "" {
				got = r.URL.Query().Get("token")
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(*token)) != 1 {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			touch()
			mu.Lock()
			err := h(w, r)
			mu.Unlock()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		}
	}
	decode := func(r *http.Request, v any) error {
		if r.Method != http.MethodPost {
			return errors.New("POST requis")
		}
		return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
	}
	ok := func(w http.ResponseWriter) error {
		w.Header().Set("Content-Type", "application/json")
		_, err := w.Write([]byte(`{"ok":true}`))
		return err
	}

	mux.HandleFunc("/info", auth(func(w http.ResponseWriter, r *http.Request) error {
		sw, sh := screenSize()
		var pt struct{ X, Y int32 }
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
		w.Header().Set("Content-Type", "application/json")
		return json.NewEncoder(w).Encode(map[string]int{"width": sw, "height": sh, "cursorX": int(pt.X), "cursorY": int(pt.Y)})
	}))
	mux.HandleFunc("/shot", auth(func(w http.ResponseWriter, r *http.Request) error {
		img, err := capture()
		if err != nil {
			return err
		}
		q := r.URL.Query()
		width, _ := strconv.Atoi(q.Get("width"))
		out := scale(img, width)
		var buf bytes.Buffer
		mime := "image/png"
		if q.Get("format") == "jpeg" || q.Get("format") == "jpg" {
			quality, _ := strconv.Atoi(q.Get("q"))
			if quality < 10 || quality > 100 {
				quality = 80
			}
			mime = "image/jpeg"
			err = jpeg.Encode(&buf, out, &jpeg.Options{Quality: quality})
		} else {
			err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, out)
		}
		if err != nil {
			return err
		}
		w.Header().Set("X-Screen-Width", strconv.Itoa(img.Bounds().Dx()))
		w.Header().Set("X-Screen-Height", strconv.Itoa(img.Bounds().Dy()))
		if q.Get("b64") == "1" {
			w.Header().Set("Content-Type", "text/plain")
			_, err = w.Write([]byte("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(buf.Bytes())))
			return err
		}
		w.Header().Set("Content-Type", mime)
		_, err = w.Write(buf.Bytes())
		return err
	}))
	mux.HandleFunc("/move", auth(func(w http.ResponseWriter, r *http.Request) error {
		var body struct{ X, Y int }
		if err := decode(r, &body); err != nil {
			return err
		}
		if err := moveTo(body.X, body.Y); err != nil {
			return err
		}
		return ok(w)
	}))
	mux.HandleFunc("/click", auth(func(w http.ResponseWriter, r *http.Request) error {
		var body struct {
			X, Y   int
			Button string
			Double bool
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		if err := click(body.X, body.Y, body.Button, body.Double); err != nil {
			return err
		}
		return ok(w)
	}))
	mux.HandleFunc("/scroll", auth(func(w http.ResponseWriter, r *http.Request) error {
		var body struct{ X, Y, Delta int }
		if err := decode(r, &body); err != nil {
			return err
		}
		if err := moveTo(body.X, body.Y); err != nil {
			return err
		}
		if err := sendInputs([]input{mouse(mouseWheel, int32(body.Delta*120))}); err != nil {
			return err
		}
		return ok(w)
	}))
	mux.HandleFunc("/type", auth(func(w http.ResponseWriter, r *http.Request) error {
		var body struct{ Text string }
		if err := decode(r, &body); err != nil {
			return err
		}
		if err := typeText(body.Text); err != nil {
			return err
		}
		return ok(w)
	}))
	mux.HandleFunc("/key", auth(func(w http.ResponseWriter, r *http.Request) error {
		var body struct{ Keys string }
		if err := decode(r, &body); err != nil {
			return err
		}
		if err := pressKeys(body.Keys); err != nil {
			return err
		}
		return ok(w)
	}))
	server := &http.Server{Addr: *addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	mux.HandleFunc("/quit", auth(func(w http.ResponseWriter, r *http.Request) error {
		go func() { time.Sleep(200 * time.Millisecond); _ = server.Close() }()
		return ok(w)
	}))
	go func() {
		for range time.Tick(time.Minute) {
			lastMu.Lock()
			quiet := time.Since(last)
			lastMu.Unlock()
			if quiet > *idle {
				log.Printf("winctl: inactif depuis %s, arrêt", quiet.Round(time.Minute))
				_ = server.Close()
				return
			}
		}
	}()
	log.Printf("winctl: écoute sur %s", *addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
