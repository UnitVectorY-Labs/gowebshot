package capture

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/UnitVectorY-Labs/gowebshot/internal/config"
)

func TestCDPSenderJSON(t *testing.T) {
	tests := []struct {
		name, response, want string
		wantErr              bool
	}{
		{"result", `{"id":1,"result":{"data":"ok"}}`, `{"data":"ok"}`, false},
		{"error", `{"id":1,"error":{"message":"failed"}}`, "CDP error", true},
		{"duplicate name", `{"id":1,"id":1,"result":{}}`, "receiving response", true},
		{"duplicate nested name", `{"id":1,"result":{"data":"a","data":"b"}}`, "receiving response", true},
		{"case-sensitive ID", `{"ID":1,"result":{}}`, "receiving response", true},
		{"invalid UTF-8", "{\"id\":1,\"result\":{\"data\":\"\xff\"}}", "receiving response", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverErr := make(chan error, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if err != nil {
					serverErr <- err
					return
				}
				defer ws.Close()
				_, request, err := ws.ReadMessage()
				if err == nil {
					var got map[string]any
					err = json.Unmarshal(request, &got)
					_, hasParams := got["params"]
					if err == nil && (got["id"] != float64(1) || got["method"] != "Page.enable" || hasParams) {
						err = fmt.Errorf("unexpected request: %s", request)
					}
				}
				if err == nil {
					err = ws.WriteMessage(websocket.TextMessage, []byte(tt.response))
				}
				serverErr <- err
			}))
			defer server.Close()
			ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ws.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result, err := (&cdpSender{ws: ws}).call(ctx, "Page.enable", nil)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("expected error containing %q, got %v", tt.want, err)
				}
			} else if err != nil || string(result) != tt.want {
				t.Fatalf("got result %s, error %v; want %s", result, err, tt.want)
			}
			if err := <-serverErr; err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCropPNG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 6, 4))
	for y := range 4 {
		for x := range 6 {
			src.Set(x, y, color.RGBA{R: uint8(x * 10), G: uint8(y * 20), B: 200, A: 255})
		}
	}

	var input bytes.Buffer
	if err := png.Encode(&input, src); err != nil {
		t.Fatalf("encoding input PNG: %v", err)
	}

	out, err := cropPNG(input.Bytes(), config.Config{
		Crop: config.Crop{Top: 1, Bottom: 1, Left: 2, Right: 1},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	cropped, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decoding cropped PNG: %v", err)
	}

	if got := cropped.Bounds().Dx(); got != 3 {
		t.Fatalf("expected cropped width 3, got %d", got)
	}
	if got := cropped.Bounds().Dy(); got != 2 {
		t.Fatalf("expected cropped height 2, got %d", got)
	}

	if got := color.RGBAModel.Convert(cropped.At(0, 0)); got != (color.RGBA{R: 20, G: 20, B: 200, A: 255}) {
		t.Fatalf("unexpected top-left pixel after crop: %#v", got)
	}
}

func TestCropPNGWithoutCropReturnsOriginal(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))

	var input bytes.Buffer
	if err := png.Encode(&input, src); err != nil {
		t.Fatalf("encoding input PNG: %v", err)
	}

	out, err := cropPNG(input.Bytes(), config.Config{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !bytes.Equal(out, input.Bytes()) {
		t.Fatal("expected PNG bytes to be returned unchanged")
	}
}

func TestCropPNGRejectsOutOfBoundsCrop(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))

	var input bytes.Buffer
	if err := png.Encode(&input, src); err != nil {
		t.Fatalf("encoding input PNG: %v", err)
	}

	_, err := cropPNG(input.Bytes(), config.Config{
		Crop: config.Crop{Left: 3},
	})
	if err == nil || err.Error() != "crop exceeded screenshot bounds" {
		t.Fatalf("expected bounds error, got %v", err)
	}
}

func TestFindChromeExplicitRejectsDirectory(t *testing.T) {
	dir := t.TempDir()
	_, err := FindChrome(dir)
	if err == nil {
		t.Fatal("expected error for directory path")
	}
	if !strings.Contains(err.Error(), "directory") {
		t.Fatalf("expected directory error, got %v", err)
	}
}

func TestFindChromeExplicitAcceptsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fake-chrome")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}

	got, err := FindChrome(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != path {
		t.Fatalf("expected %q, got %q", path, got)
	}
}

func TestWaitForCDPFailsFastOnProcessExit(t *testing.T) {
	procDone := make(chan error, 1)
	stderrBuf := &limitedBuffer{max: 1024}
	_, _ = stderrBuf.Write([]byte("fatal chrome startup error\n"))
	procDone <- errors.New("exit status 1")

	procExited := false
	start := time.Now()
	err := waitForCDP(context.Background(), loopbackHTTPClient(), "http://127.0.0.1:1", procDone, &procExited, stderrBuf)
	if err == nil {
		t.Fatal("expected error when Chrome exits prematurely")
	}
	if !procExited {
		t.Fatal("expected procExited to be set")
	}
	if !strings.Contains(err.Error(), "fatal chrome startup error") {
		t.Fatalf("expected Chrome stderr in error, got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("waitForCDP did not fail fast: took %v", time.Since(start))
	}
}

func TestWaitForCDPAndGetPageWSURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"Browser":"Chrome"}`))
		case "/json":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[
				{"type":"service_worker","webSocketDebuggerUrl":"ws://127.0.0.1/sw"},
				{"type":"page","webSocketDebuggerUrl":"ws://127.0.0.1/page/1"}
			]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := loopbackHTTPClient()
	procDone := make(chan error, 1)
	procExited := false

	if err := waitForCDP(context.Background(), client, srv.URL, procDone, &procExited, nil); err != nil {
		t.Fatalf("waitForCDP failed: %v", err)
	}

	wsURL, err := getPageWSURL(context.Background(), client, srv.URL)
	if err != nil {
		t.Fatalf("getPageWSURL failed: %v", err)
	}
	if wsURL != "ws://127.0.0.1/page/1" {
		t.Fatalf("expected page WS URL, got %q", wsURL)
	}
}

func newMockCDPServer(t *testing.T, handler func(conn *websocket.Conn)) (*cdpSender, func()) {
	t.Helper()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		handler(conn)
	}))

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		srv.Close()
		t.Fatalf("dialing mock CDP server: %v", err)
	}

	cleanup := func() {
		_ = ws.Close()
		srv.Close()
	}
	return &cdpSender{ws: ws}, cleanup
}

func TestNavigateAndWait_WaitsForLoadEventFired(t *testing.T) {
	send, cleanup := newMockCDPServer(t, func(conn *websocket.Conn) {
		var req cdpRequest
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{
			"id":     req.ID,
			"result": map[string]any{"frameId": "f1", "loaderId": "l1"},
		})
		_ = conn.WriteJSON(map[string]any{
			"method": "Page.frameStartedLoading",
			"params": map[string]any{"frameId": "f1"},
		})
		_ = conn.WriteJSON(map[string]any{
			"method": "Page.loadEventFired",
			"params": map[string]any{"timestamp": 123.4},
		})
	})
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := navigateAndWait(ctx, send, "https://example.com"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNavigateAndWait_HandlesBufferedLoadEvent(t *testing.T) {
	send, cleanup := newMockCDPServer(t, func(conn *websocket.Conn) {
		var req cdpRequest
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		// Send loadEventFired BEFORE the Page.navigate response to verify buffering.
		_ = conn.WriteJSON(map[string]any{
			"method": "Page.loadEventFired",
			"params": map[string]any{"timestamp": 456.7},
		})
		_ = conn.WriteJSON(map[string]any{
			"id":     req.ID,
			"result": map[string]any{"frameId": "f1", "loaderId": "l1"},
		})
	})
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := navigateAndWait(ctx, send, "https://example.com"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNavigateAndWait_ReportsNavigationErrorText(t *testing.T) {
	send, cleanup := newMockCDPServer(t, func(conn *websocket.Conn) {
		var req cdpRequest
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{
			"id":     req.ID,
			"result": map[string]any{"frameId": "f1", "errorText": "net::ERR_NAME_NOT_RESOLVED"},
		})
	})
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := navigateAndWait(ctx, send, "https://nonexistent.invalid")
	if err == nil {
		t.Fatal("expected error for navigation errorText")
	}
	if !strings.Contains(err.Error(), "net::ERR_NAME_NOT_RESOLVED") {
		t.Fatalf("expected ERR_NAME_NOT_RESOLVED in error, got %v", err)
	}
}

func TestEvalJS_DetectsExceptionDetails(t *testing.T) {
	send, cleanup := newMockCDPServer(t, func(conn *websocket.Conn) {
		var req cdpRequest
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		payload := jsontext.Value(`{"exceptionDetails":{"text":"Uncaught","exception":{"description":"TypeError: cannot set zoom"}}}`)
		data, err := json.Marshal(map[string]any{
			"id":     req.ID,
			"result": payload,
		})
		if err == nil {
			_ = conn.WriteMessage(websocket.TextMessage, data)
		}
	})
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := evalJS(ctx, send, "document.body.style.zoom = '1.5'")
	if err == nil {
		t.Fatal("expected error when JS throws exception")
	}
	if !strings.Contains(err.Error(), "TypeError: cannot set zoom") {
		t.Fatalf("unexpected error: %v", err)
	}
}
