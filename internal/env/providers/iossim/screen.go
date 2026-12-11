package iossim

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agentos/agentos/internal/desktop"
	"github.com/agentos/agentos/internal/desktop/screen"
)

var simulatorInput sync.Mutex

func (d *device) Screenshot(ctx context.Context, _ int) ([]byte, error) {
	f, err := os.CreateTemp("", "agentos-iossim-*.png")
	if err != nil {
		return nil, err
	}
	tmpPath := f.Name()
	_ = f.Close()
	defer os.Remove(tmpPath)

	if _, err := d.command(ctx, "simctl", "io", d.udid, "screenshot", "--type=png", tmpPath); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("iOS Simulator 截图读取失败 / screenshot read failed: %w", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("iOS Simulator 截图不可用 / screenshot unavailable: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 16_000_000 {
		return nil, errors.New("unsupported iOS Simulator display dimensions")
	}
	return data, nil
}

func (d *device) ServeScreen(ctx context.Context, conn desktop.Conn, params map[string]string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(d.lifetime, cancel)
	defer stop()

	capt := &capture{ctx: ctx, device: d}
	p := screen.Provider{
		NewCapturer: func() (screen.Capturer, error) { return capt, nil },
		NewInjector: func() (screen.Injector, error) {
			return &touch{ctx: ctx, device: d, bounds: &capt.bounds}, nil
		},
		DynamicBounds: true,
		MaxFPS:        4,
		Logf:          log.Printf,
	}
	return p.Serve(ctx, conn, params)
}

type capture struct {
	ctx    context.Context
	device *device
	bounds atomic.Pointer[image.Rectangle]
	first  *image.RGBA
}

func (c *capture) Close() error { return nil }

func (c *capture) Displays() ([]image.Rectangle, error) {
	frame, err := c.Capture(image.Rectangle{})
	if err != nil {
		return nil, err
	}
	c.first = frame
	return []image.Rectangle{frame.Bounds()}, nil
}

func (c *capture) Capture(_ image.Rectangle) (*image.RGBA, error) {
	if c.first != nil {
		frame := c.first
		c.first = nil
		return frame, nil
	}
	data, err := c.device.Screenshot(c.ctx, 0)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	c.bounds.Store(&bounds)
	frame := image.NewRGBA(bounds)
	draw.Draw(frame, bounds, img, bounds.Min, draw.Src)
	return frame, nil
}

type touch struct {
	ctx    context.Context
	device *device
	bounds *atomic.Pointer[image.Rectangle]
	start  image.Point
	at     time.Time
	area   image.Rectangle
}

func (t *touch) Close() error           { return nil }
func (t *touch) CancelGesture()         { t.at = time.Time{} }
func (*touch) MouseMove(int, int) error { return nil }

func (t *touch) currentBounds() (image.Rectangle, bool) {
	p := t.bounds.Load()
	if p == nil || p.Dx() < 1 || p.Dy() < 1 {
		return image.Rectangle{}, false
	}
	return *p, true
}

func (t *touch) MouseButton(x, y, button int, down bool) error {
	if button != 0 {
		return nil
	}
	bounds, ok := t.currentBounds()
	if !ok {
		return nil
	}
	point := image.Pt(x, y)
	if down {
		t.start, t.at, t.area = point, time.Now(), bounds
		return nil
	}
	if t.at.IsZero() {
		return nil
	}
	duration := time.Since(t.at).Milliseconds()
	t.CancelGesture()
	if t.area != bounds || !point.In(bounds) {
		return nil
	}
	delta := point.Sub(t.start)
	if delta.X*delta.X+delta.Y*delta.Y < 64 {
		if duration < 500 {
			return t.tap(x, y, bounds)
		}
		return t.swipe(t.start, t.start, bounds, int(min(max(duration, 500), 1500)))
	}
	return t.swipe(t.start, point, bounds, int(min(max(duration, 100), 1500)))
}

func (t *touch) MouseWheel(x, y, _, dy int) error {
	bounds, ok := t.currentBounds()
	if !ok {
		return nil
	}
	step := bounds.Dy() / 6
	if dy == 0 || step == 0 {
		return nil
	}
	if dy > 0 {
		step = -step
	}
	endY := min(max(y+step, 0), bounds.Max.Y-1)
	return t.swipe(image.Pt(x, y), image.Pt(x, endY), bounds, 180)
}

func (t *touch) scaleFactor(bounds image.Rectangle) float64 {
	// Retina iPhones are 3x (width >= 1000 & portrait aspect > 1.8); iPads & older iPhones are 2x.
	w, h := bounds.Dx(), bounds.Dy()
	shortSide, longSide := w, h
	if shortSide > longSide {
		shortSide, longSide = longSide, shortSide
	}
	if shortSide >= 1000 && float64(longSide)/float64(shortSide) > 1.75 {
		return 3.0
	}
	return 2.0
}

func (t *touch) tap(x, y int, bounds image.Rectangle) error {
	if t.device.idbPath != "" {
		scale := t.scaleFactor(bounds)
		px := strconv.Itoa(int(math.Round(float64(x) / scale)))
		py := strconv.Itoa(int(math.Round(float64(y) / scale)))
		_, err := t.device.idbCommand(t.ctx, t.device.idbPath, nil, "ui", "tap", "--udid", t.device.udid, px, py)
		return err
	}
	return t.simWindowPointer(x, y, x, y, bounds, 40)
}

func (t *touch) swipe(start, end image.Point, bounds image.Rectangle, millis int) error {
	if t.device.idbPath != "" {
		scale := t.scaleFactor(bounds)
		x1 := strconv.Itoa(int(math.Round(float64(start.X) / scale)))
		y1 := strconv.Itoa(int(math.Round(float64(start.Y) / scale)))
		x2 := strconv.Itoa(int(math.Round(float64(end.X) / scale)))
		y2 := strconv.Itoa(int(math.Round(float64(end.Y) / scale)))
		dur := fmt.Sprintf("%.2f", float64(millis)/1000.0)
		_, err := t.device.idbCommand(t.ctx, t.device.idbPath, nil, "ui", "swipe", "--udid", t.device.udid, x1, y1, x2, y2, "--duration", dur)
		return err
	}
	return t.simWindowPointer(start.X, start.Y, end.X, end.Y, bounds, millis)
}

func (t *touch) Key(key screen.KeyDef, down bool) error {
	if !down {
		return nil
	}
	if t.device.idbPath != "" {
		return t.keyIDB(key)
	}
	return t.keySimulatorApp(key)
}

func (t *touch) keyIDB(key screen.KeyDef) error {
	switch key.VK {
	case 0x1B, 0x24: // Escape / Home -> Home button
		_, err := t.device.idbCommand(t.ctx, t.device.idbPath, nil, "ui", "button", "--udid", t.device.udid, "HOME")
		return err
	case 0x71: // F2 -> Lock button
		_, err := t.device.idbCommand(t.ctx, t.device.idbPath, nil, "ui", "button", "--udid", t.device.udid, "LOCK")
		return err
	}
	hid, ok := vkToUSBHID[key.VK]
	if !ok {
		return nil
	}
	_, err := t.device.idbCommand(t.ctx, t.device.idbPath, nil, "ui", "key", "--udid", t.device.udid, strconv.Itoa(hid))
	return err
}

func (t *touch) keySimulatorApp(key screen.KeyDef) error {
	if hostGOOS() != "darwin" {
		return errors.New(nonMacHint)
	}
	var shortcut string
	switch key.VK {
	case 0x1B, 0x24: // Escape / Home -> Shift+Cmd+H (Device -> Home)
		shortcut = `keystroke "h" using {command down, shift down}`
	case 0x71: // F2 -> Cmd+L (Device -> Lock)
		shortcut = `keystroke "l" using {command down}`
	case 0x72: // F3 -> Ctrl+Cmd+Z (Device -> Shake)
		shortcut = `keystroke "z" using {command down, control down}`
	case 0x08:
		shortcut = `key code 51` // Delete/Backspace
	case 0x09:
		shortcut = `key code 48` // Tab
	case 0x0D:
		shortcut = `key code 36` // Return
	case 0x20:
		shortcut = `key code 49` // Space
	case 0x25:
		shortcut = `key code 123` // Left
	case 0x26:
		shortcut = `key code 126` // Up
	case 0x27:
		shortcut = `key code 124` // Right
	case 0x28:
		shortcut = `key code 125` // Down
	default:
		if key.VK >= 'A' && key.VK <= 'Z' {
			shortcut = fmt.Sprintf(`keystroke "%c"`, rune(key.VK-'A'+'a'))
		} else if key.VK >= '0' && key.VK <= '9' {
			shortcut = fmt.Sprintf(`keystroke "%c"`, rune(key.VK))
		} else {
			return nil
		}
	}
	return t.simulatorShortcut(shortcut)
}

func (t *touch) simulatorShortcut(shortcut string) error {
	simulatorInput.Lock()
	defer simulatorInput.Unlock()
	script := fmt.Sprintf(`tell application "Simulator" to activate
tell application "System Events" to tell process "Simulator"
  set matches to every window whose name starts with %q
  if (count of matches) is not 1 then error "Simulator window not open or ambiguous"
  set value of attribute "AXMain" of item 1 of matches to true
  %s
end tell`, t.device.deviceName, shortcut)
	_, err := t.device.osaCommand(t.ctx, "osascript", nil, "-e", script)
	if err != nil {
		return formatAccessibilityErr(err)
	}
	return nil
}

func (t *touch) Text(value string) error {
	if len(value) > 2000 {
		return errors.New("iOS Simulator text exceeds 2000 bytes")
	}
	if t.device.idbPath != "" && isPrintableASCII(value) {
		_, err := t.device.idbCommand(t.ctx, t.device.idbPath, nil, "ui", "text", "--udid", t.device.udid, value)
		return err
	}
	// Copy UTF-8 text into the simulator pasteboard via xcrun simctl pbcopy.
	xcrun, err := xcrunPath()
	if err != nil {
		return err
	}
	if _, err := t.device.osaCommand(t.ctx, xcrun, []byte(value), "simctl", "pbcopy", t.device.udid); err != nil {
		return err
	}
	if hostGOOS() == "darwin" {
		return t.simulatorShortcut(`keystroke "v" using {command down}`)
	}
	return nil
}

func isPrintableASCII(s string) bool {
	for _, r := range s {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return true
}

// simWindowPointer maps framebuffer coordinates to the Simulator.app screen group
// and posts CoreGraphics mouse events via JXA (zero external dependencies).
func (t *touch) simWindowPointer(x1, y1, x2, y2 int, bounds image.Rectangle, millis int) error {
	if hostGOOS() != "darwin" {
		return errors.New(nonMacHint)
	}
	simulatorInput.Lock()
	defer simulatorInput.Unlock()
	jxa := fmt.Sprintf(`
ObjC.import("CoreGraphics");
ObjC.import("Foundation");
var se = Application("System Events");
var sim = Application("Simulator");
sim.activate();
var proc = se.processes.byName("Simulator");
if (!proc.exists() || proc.windows.length === 0) {
  throw new Error("Simulator window not open");
}
var want = %q;
var matches = [];
for (var i = 0; want.length > 0 && i < proc.windows.length; i++) {
  var w = proc.windows[i];
  if (String(w.name()).indexOf(want) === 0) matches.push(w);
}
if (matches.length !== 1) throw new Error("Simulator window not open or ambiguous");
var win = matches[0];
win.attributes.byName("AXMain").value = true;
var grp = win.groups[0];
var pos = grp.position();
var sz = grp.size();
var sx1 = pos[0] + (%d / %d) * sz[0];
var sy1 = pos[1] + (%d / %d) * sz[1];
var sx2 = pos[0] + (%d / %d) * sz[0];
var sy2 = pos[1] + (%d / %d) * sz[1];
var p1 = $.CGPointMake(sx1, sy1);
var p2 = $.CGPointMake(sx2, sy2);
var down = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseDown, p1, $.kCGMouseButtonLeft);
$.CGEventPost($.kCGHIDEventTap, down);
var durSec = %d / 1000.0;
var steps = Math.max(1, Math.min(20, Math.round(durSec * 30)));
if (Math.abs(sx2 - sx1) > 1 || Math.abs(sy2 - sy1) > 1) {
  for (var s = 1; s <= steps; s++) {
    $.NSThread.sleepForTimeInterval(durSec / steps);
    var pt = $.CGPointMake(sx1 + (sx2 - sx1) * (s / steps), sy1 + (sy2 - sy1) * (s / steps));
    var drag = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseDragged, pt, $.kCGMouseButtonLeft);
    $.CGEventPost($.kCGHIDEventTap, drag);
  }
} else if (durSec > 0.05) {
  $.NSThread.sleepForTimeInterval(durSec);
}
var up = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseUp, p2, $.kCGMouseButtonLeft);
$.CGEventPost($.kCGHIDEventTap, up);
`, t.device.deviceName, x1, bounds.Dx(), y1, bounds.Dy(), x2, bounds.Dx(), y2, bounds.Dy(), millis)

	if _, err := t.device.osaCommand(t.ctx, "osascript", nil, "-l", "JavaScript", "-e", jxa); err != nil {
		return formatAccessibilityErr(err)
	}
	return nil
}

func formatAccessibilityErr(err error) error {
	msg := err.Error()
	if strings.Contains(msg, "not allowed assistive access") || strings.Contains(msg, "(-1719)") || strings.Contains(msg, "(-25211)") {
		return errors.New("Simulator 触控/按键注入需要 macOS「辅助功能」权限，或安装 idb（fb-idb）以无窗口模式交互")
	}
	if strings.Contains(msg, "Simulator window not open") {
		return errors.New("请先点击「在宿主 Mac 打开模拟器」，或安装 idb 以无窗口模式交互")
	}
	return err
}

// USB HID Usage IDs (page 0x07) used by `idb ui key`.
var vkToUSBHID = map[uint16]int{
	0x08: 42, // Backspace
	0x09: 43, // Tab
	0x0D: 40, // Return
	0x20: 44, // Space
	0x25: 80, // Left
	0x26: 82, // Up
	0x27: 79, // Right
	0x28: 81, // Down
	'A':  4, 'B': 5, 'C': 6, 'D': 7, 'E': 8, 'F': 9, 'G': 10, 'H': 11,
	'I': 12, 'J': 13, 'K': 14, 'L': 15, 'M': 16, 'N': 17, 'O': 18, 'P': 19,
	'Q': 20, 'R': 21, 'S': 22, 'T': 23, 'U': 24, 'V': 25, 'W': 26, 'X': 27,
	'Y': 28, 'Z': 29,
	'1': 30, '2': 31, '3': 32, '4': 33, '5': 34, '6': 35, '7': 36, '8': 37, '9': 38, '0': 39,
}
