package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/agentos/agentos/internal/desktop"
	"github.com/agentos/agentos/internal/desktop/screen"
)

func (d *device) Screenshot(ctx context.Context, _ int) ([]byte, error) {
	data, err := d.run(ctx, "exec-out", "screencap", "-p")
	if err != nil {
		return nil, err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("ADB 截图不可用 / ADB screenshot unavailable: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 12_000_000 {
		return nil, errors.New("unsupported Android display dimensions")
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

func (t *touch) input(args ...string) error {
	_, err := t.device.run(t.ctx, append([]string{"shell", "input"}, args...)...)
	return err
}

func (t *touch) Close() error           { return nil }
func (t *touch) CancelGesture()         { t.at = time.Time{} }
func (*touch) MouseMove(int, int) error { return nil }

func (t *touch) MouseButton(x, y, button int, down bool) error {
	if button != 0 {
		return nil
	}
	bounds := *t.bounds.Load()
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
			return t.input("tap", strconv.Itoa(x), strconv.Itoa(y))
		}
		point = t.start
	}
	return t.swipe(t.start, point, int(min(max(duration, 100), 1500)))
}

func (t *touch) swipe(start, end image.Point, millis int) error {
	return t.input("swipe", strconv.Itoa(start.X), strconv.Itoa(start.Y),
		strconv.Itoa(end.X), strconv.Itoa(end.Y), strconv.Itoa(millis))
}

func (t *touch) MouseWheel(x, y, _, dy int) error {
	bounds := *t.bounds.Load()
	step := bounds.Dy() / 6
	if dy == 0 || step == 0 {
		return nil
	}
	if dy > 0 {
		step = -step
	}
	return t.swipe(image.Pt(x, y), image.Pt(x, min(max(y+step, 0), bounds.Max.Y-1)), 180)
}

var keys = map[uint16]string{
	0x08: "KEYCODE_DEL",
	0x09: "KEYCODE_TAB",
	0x0D: "KEYCODE_ENTER",
	0x1B: "KEYCODE_BACK",
	0x20: "KEYCODE_SPACE",
	0x24: "KEYCODE_HOME",
	0x25: "KEYCODE_DPAD_LEFT",
	0x26: "KEYCODE_DPAD_UP",
	0x27: "KEYCODE_DPAD_RIGHT",
	0x28: "KEYCODE_DPAD_DOWN",
	0x71: "KEYCODE_APP_SWITCH", // F2
}

func (t *touch) Key(key screen.KeyDef, down bool) error {
	if !down {
		return nil
	}
	code := keys[key.VK]
	if key.VK >= 'A' && key.VK <= 'Z' || key.VK >= '0' && key.VK <= '9' {
		code = "KEYCODE_" + string(rune(key.VK))
	}
	if code == "" {
		return nil
	}
	return t.input("keyevent", code)
}

func (t *touch) Text(value string) error {
	if len(value) > 1000 {
		return errors.New("Android text exceeds 1000 characters")
	}
	for _, ch := range value {
		if ch < ' ' || ch > '~' {
			return errors.New("Android ADB input supports printable ASCII text")
		}
	}
	// adb shell assembles its arguments into a remote shell command.
	value = strings.ReplaceAll(value, "'", "'\\''")
	value = strings.ReplaceAll(value, " ", "%s")
	return t.input("text", "'"+value+"'")
}
