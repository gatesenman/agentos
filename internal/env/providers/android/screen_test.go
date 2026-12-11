package android

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/agentos/agentos/internal/desktop"
	"github.com/agentos/agentos/internal/desktop/screen"
)

func pngFrame(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAndroidScreen(t *testing.T) {
	portrait, landscape := pngFrame(t, 20, 30), pngFrame(t, 30, 20)
	c := &memoryConn{done: make(chan struct{}), reads: make(chan []byte), writes: make(chan message)}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	lifetime, closeDevice := context.WithCancel(ctx)
	defer closeDevice()
	touchEvents := make(chan []string, 4)
	d := &device{
		serial: "emulator-5554", lifetime: lifetime, close: closeDevice,
		command: func(ctx context.Context, args ...string) ([]byte, error) {
			if !slices.Equal(args[:2], []string{"-s", "emulator-5554"}) {
				return nil, errors.New("missing serial")
			}
			switch args[2] {
			case "exec-out":
				if portrait != nil {
					data := portrait
					portrait = nil
					return data, nil
				}
				return landscape, nil
			case "shell":
				touchEvents <- args[3:]
			}
			return nil, nil
		},
	}
	done := make(chan error, 1)
	go func() {
		done <- d.ServeScreen(ctx, c, map[string]string{"fps": "30"})
	}()
	hello := expectHello(t, c.receive(t, ctx), 20, 30)
	if hello.FPS != 4 {
		t.Fatalf("FPS ceiling ignored: %+v", hello)
	}
	checkFrame(t, c.receive(t, ctx), 20, 30)
	expectHello(t, c.receive(t, ctx), 30, 20)
	checkFrame(t, c.receive(t, ctx), 30, 20)

	for _, input := range []string{
		`{"type":"mouse","action":"down","x":8,"y":6}`,
		`{"type":"mouse","action":"up","x":8,"y":6}`,
		`{"type":"key","action":"down","code":"Escape"}`,
		`{"type":"text","text":"it's ok"}`,
	} {
		c.send(t, ctx, input)
	}
	want := [][]string{
		{"input", "tap", "8", "6"},
		{"input", "keyevent", "KEYCODE_BACK"},
		{"input", "text", "'it'\\''s%sok'"},
	}
	for _, expected := range want {
		select {
		case actual := <-touchEvents:
			if !reflect.DeepEqual(actual, expected) {
				t.Errorf("ADB args: got %q want %q", actual, expected)
			}
		case <-ctx.Done():
			t.Fatal("no Android input received")
		}
	}
	c.send(t, ctx, `{"type":"mouse","action":"down","x":8,"y":6}`)
	_ = c.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("screen did not stop after disconnect")
	}
	select {
	case ghost := <-touchEvents:
		t.Fatalf("disconnect injected an event: %q", ghost)
	default:
	}
}

type message struct {
	kind int
	data []byte
}

type memoryConn struct {
	done   chan struct{}
	reads  chan []byte
	writes chan message
	once   sync.Once
}

func (c *memoryConn) ReadMessage() (int, []byte, error) {
	select {
	case data := <-c.reads:
		return desktop.TextMessage, data, nil
	case <-c.done:
		return 0, nil, io.EOF
	}
}

func (c *memoryConn) WriteMessage(kind int, data []byte) error {
	select {
	case c.writes <- message{kind, data}:
		return nil
	case <-c.done:
		return io.EOF
	}
}

func (c *memoryConn) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func (c *memoryConn) receive(t *testing.T, ctx context.Context) message {
	t.Helper()
	select {
	case msg := <-c.writes:
		return msg
	case <-ctx.Done():
		t.Fatal("no desktop frame received")
		return message{}
	}
}

func (c *memoryConn) send(t *testing.T, ctx context.Context, input string) {
	t.Helper()
	select {
	case c.reads <- []byte(input):
	case <-ctx.Done():
		t.Fatal("Android screen did not accept input")
	}
}

func expectHello(t *testing.T, msg message, w, h int) screen.Hello {
	t.Helper()
	var hello screen.Hello
	if err := json.Unmarshal(msg.data, &hello); err != nil || msg.kind != desktop.TextMessage ||
		hello.Type != "hello" || hello.Width != w || hello.Height != h || !hello.Input {
		t.Fatalf("unexpected hello: %s (err %v)", msg.data, err)
	}
	return hello
}

func checkFrame(t *testing.T, msg message, w, h int) {
	t.Helper()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(msg.data))
	if err != nil || msg.kind != desktop.BinaryMessage || cfg.Width != w || cfg.Height != h {
		t.Fatalf("unexpected JPEG frame: %+v (%v)", cfg, err)
	}
}
