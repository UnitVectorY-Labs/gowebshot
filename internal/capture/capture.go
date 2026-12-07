package capture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/UnitVectorY-Labs/gowebshot/internal/config"
)

// cdpRequest represents a Chrome DevTools Protocol command.
type cdpRequest struct {
	ID     int            `json:"id"`
	Method string         `json:"method"`
	Params map[string]any `json:"params,omitempty"`
}

// cdpResponse represents a Chrome DevTools Protocol response or event.
type cdpResponse struct {
	ID     int            `json:"id,omitempty"`
	Method string         `json:"method,omitempty"`
	Params jsontext.Value `json:"params,omitempty"`
	Result jsontext.Value `json:"result,omitempty"`
	Error  jsontext.Value `json:"error,omitempty"`
}

type cdpEvent struct {
	Method string
	Params jsontext.Value
}

const maxBufferedEvents = 1024

// cdpSender manages sending CDP commands and reading responses/events over a WebSocket.
type cdpSender struct {
	ws     *websocket.Conn
	nextID int
	events []cdpEvent
}

func (s *cdpSender) clearEvents() {
	s.events = nil
}

func (s *cdpSender) bufferEvent(method string, params jsontext.Value) {
	if method == "" {
		return
	}
	if len(s.events) >= maxBufferedEvents {
		s.events = s.events[1:]
	}
	s.events = append(s.events, cdpEvent{Method: method, Params: params})
}

func (s *cdpSender) popBufferedEvent(method string) (jsontext.Value, bool) {
	for i, ev := range s.events {
		if ev.Method == method {
			params := ev.Params
			s.events = append(s.events[:i], s.events[i+1:]...)
			return params, true
		}
	}
	return nil, false
}

func (s *cdpSender) readResponse() (cdpResponse, error) {
	var resp cdpResponse
	_, data, err := s.ws.ReadMessage()
	if err != nil {
		return resp, err
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return resp, err
	}
	return resp, nil
}

// call sends a CDP command and blocks until the matching response arrives,
// buffering any interleaved CDP events.
func (s *cdpSender) call(ctx context.Context, method string, params map[string]any) (jsontext.Value, error) {
	s.nextID++
	id := s.nextID

	if deadline, ok := ctx.Deadline(); ok {
		if err := s.ws.SetWriteDeadline(deadline); err != nil {
			return nil, fmt.Errorf("setting write deadline: %w", err)
		}
	}

	msg := cdpRequest{
		ID:     id,
		Method: method,
		Params: params,
	}
	data, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("encoding %s: %w", method, err)
	}
	if err := s.ws.WriteMessage(websocket.TextMessage, data); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("context cancelled sending %s: %w", method, ctx.Err())
		}
		return nil, fmt.Errorf("sending %s: %w", method, err)
	}

	for {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("context cancelled waiting for %s: %w", method, ctx.Err())
		}

		if deadline, ok := ctx.Deadline(); ok {
			if err := s.ws.SetReadDeadline(deadline); err != nil {
				return nil, fmt.Errorf("setting read deadline: %w", err)
			}
		}

		resp, err := s.readResponse()
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("context cancelled waiting for %s: %w", method, ctx.Err())
			}
			return nil, fmt.Errorf("receiving response for %s: %w", method, err)
		}

		if resp.ID == 0 && resp.Method != "" {
			s.bufferEvent(resp.Method, resp.Params)
			continue
		}
		if resp.ID != id {
			continue
		}
		if resp.Error != nil {
			return nil, fmt.Errorf("CDP error for %s: %s", method, string(resp.Error))
		}
		return resp.Result, nil
	}
}

// waitForEvent waits for a CDP event with the given method name, first checking
// any events already buffered during prior command calls.
func (s *cdpSender) waitForEvent(ctx context.Context, method string) (jsontext.Value, error) {
	if params, ok := s.popBufferedEvent(method); ok {
		return params, nil
	}

	for {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("context cancelled waiting for %s: %w", method, ctx.Err())
		}

		if deadline, ok := ctx.Deadline(); ok {
			if err := s.ws.SetReadDeadline(deadline); err != nil {
				return nil, fmt.Errorf("setting read deadline: %w", err)
			}
		}

		resp, err := s.readResponse()
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("context cancelled waiting for %s: %w", method, ctx.Err())
			}
			return nil, fmt.Errorf("receiving event %s: %w", method, err)
		}

		if resp.ID == 0 && resp.Method == method {
			return resp.Params, nil
		}
		if resp.ID == 0 && resp.Method != "" {
			s.bufferEvent(resp.Method, resp.Params)
		}
	}
}

type limitedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.max - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			b.buf.Write(p[:rem])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func loopbackHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
	}
}

// Capture takes a screenshot of the URL described by cfg and returns PNG bytes.
func Capture(parentCtx context.Context, cfg config.Config) ([]byte, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}

	chromePath, err := FindChrome(cfg.ChromePath)
	if err != nil {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", "gowebshot-*")
	if err != nil {
		return nil, fmt.Errorf("creating temp directory: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("finding free port: %w", err)
	}

	captureWidth := cfg.CaptureWidth()
	captureHeight := cfg.CaptureHeight()

	stderrBuf := &limitedBuffer{max: 8192}
	cmd := exec.Command(chromePath,
		"--headless",
		"--disable-gpu",
		"--no-sandbox",
		"--disable-dev-shm-usage",
		"--hide-scrollbars",
		fmt.Sprintf("--remote-debugging-port=%d", port),
		fmt.Sprintf("--user-data-dir=%s", tmpDir),
		fmt.Sprintf("--window-size=%d,%d", captureWidth, captureHeight),
	)
	cmd.Stderr = stderrBuf
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting Chrome: %w", err)
	}

	procDone := make(chan error, 1)
	go func() {
		procDone <- cmd.Wait()
	}()
	procExited := false
	defer func() {
		if !procExited {
			_ = cmd.Process.Kill()
			<-procDone
		}
	}()

	totalTimeout := 45*time.Second + max(cfg.Delay, 0)
	ctx, cancel := context.WithTimeout(parentCtx, totalTimeout)
	defer cancel()

	client := loopbackHTTPClient()
	debugURL := fmt.Sprintf("http://127.0.0.1:%d", port)

	if err := waitForCDP(ctx, client, debugURL, procDone, &procExited, stderrBuf); err != nil {
		return nil, err
	}

	wsURL, err := getPageWSURL(ctx, client, debugURL)
	if err != nil {
		return nil, err
	}

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		Proxy:            nil,
	}
	ws, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("connecting to CDP WebSocket: %w", err)
	}
	defer ws.Close()

	stopCancelWatcher := context.AfterFunc(ctx, func() {
		_ = ws.Close()
	})
	defer stopCancelWatcher()

	send := &cdpSender{ws: ws}

	if _, err := send.call(ctx, "Page.enable", nil); err != nil {
		return nil, fmt.Errorf("Page.enable: %w", err)
	}
	if _, err := send.call(ctx, "Runtime.enable", nil); err != nil {
		return nil, fmt.Errorf("Runtime.enable: %w", err)
	}

	if _, err := send.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width":             captureWidth,
		"height":            captureHeight,
		"deviceScaleFactor": 1,
		"mobile":            false,
	}); err != nil {
		return nil, fmt.Errorf("Emulation.setDeviceMetricsOverride: %w", err)
	}

	targetURL := strings.TrimSpace(cfg.URL)
	if err := navigateAndWait(ctx, send, targetURL); err != nil {
		return nil, err
	}

	if cfg.Zoom != 1.0 {
		expr := fmt.Sprintf("(document.body || document.documentElement).style.zoom = '%g'", cfg.Zoom)
		if err := evalJS(ctx, send, expr); err != nil {
			return nil, fmt.Errorf("applying zoom: %w", err)
		}
	}

	if cfg.Scroll > 0 {
		expr := fmt.Sprintf("window.scrollBy(0, %d)", cfg.Scroll)
		if err := evalJS(ctx, send, expr); err != nil {
			return nil, fmt.Errorf("applying scroll: %w", err)
		}
	}

	// Allow the page to settle after navigation, zoom, and scroll adjustments.
	if cfg.Delay > 0 {
		timer := time.NewTimer(cfg.Delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("context cancelled during delay: %w", ctx.Err())
		case <-timer.C:
		}
	}

	result, err := send.call(ctx, "Page.captureScreenshot", map[string]any{
		"format": "png",
	})
	if err != nil {
		return nil, fmt.Errorf("capturing screenshot: %w", err)
	}

	var screenshot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(result, &screenshot); err != nil {
		return nil, fmt.Errorf("parsing screenshot result: %w", err)
	}

	pngBytes, err := base64.StdEncoding.DecodeString(screenshot.Data)
	if err != nil {
		return nil, fmt.Errorf("decoding screenshot data: %w", err)
	}

	pngBytes, err = cropPNG(pngBytes, cfg)
	if err != nil {
		return nil, err
	}

	return pngBytes, nil
}

func navigateAndWait(ctx context.Context, send *cdpSender, targetURL string) error {
	send.clearEvents()

	result, err := send.call(ctx, "Page.navigate", map[string]any{
		"url": targetURL,
	})
	if err != nil {
		return fmt.Errorf("Page.navigate: %w", err)
	}

	var navResult struct {
		LoaderID  string `json:"loaderId"`
		ErrorText string `json:"errorText"`
	}
	if len(result) > 0 {
		if err := json.Unmarshal(result, &navResult); err != nil {
			return fmt.Errorf("parsing Page.navigate result: %w", err)
		}
	}
	if navResult.ErrorText != "" {
		return fmt.Errorf("navigating to %s: %s", targetURL, navResult.ErrorText)
	}
	if navResult.LoaderID == "" {
		return nil
	}

	loadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if _, err := send.waitForEvent(loadCtx, "Page.loadEventFired"); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("context cancelled waiting for page load: %w", ctx.Err())
		}
		if loadCtx.Err() != nil {
			return fmt.Errorf("timeout waiting for page to load")
		}
		return fmt.Errorf("waiting for page load: %w", err)
	}

	return nil
}

func evalJS(ctx context.Context, send *cdpSender, expression string) error {
	result, err := send.call(ctx, "Runtime.evaluate", map[string]any{
		"expression": expression,
	})
	if err != nil {
		return err
	}

	var evalResp struct {
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if len(result) > 0 {
		if err := json.Unmarshal(result, &evalResp); err != nil {
			return fmt.Errorf("parsing Runtime.evaluate result: %w", err)
		}
	}
	if evalResp.ExceptionDetails != nil {
		if evalResp.ExceptionDetails.Exception != nil && evalResp.ExceptionDetails.Exception.Description != "" {
			return fmt.Errorf("%s", evalResp.ExceptionDetails.Exception.Description)
		}
		if evalResp.ExceptionDetails.Text != "" {
			return fmt.Errorf("%s", evalResp.ExceptionDetails.Text)
		}
		return fmt.Errorf("JavaScript evaluation failed")
	}

	return nil
}

func cropPNG(pngBytes []byte, cfg config.Config) ([]byte, error) {
	if cfg.Crop.IsZero() {
		return pngBytes, nil
	}

	src, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, fmt.Errorf("decoding PNG for crop: %w", err)
	}

	bounds := src.Bounds()
	cropRect := image.Rect(
		bounds.Min.X+cfg.Crop.Left,
		bounds.Min.Y+cfg.Crop.Top,
		bounds.Max.X-cfg.Crop.Right,
		bounds.Max.Y-cfg.Crop.Bottom,
	)

	if cropRect.Empty() {
		return nil, fmt.Errorf("crop removed the entire image")
	}
	if !cropRect.In(bounds) {
		return nil, fmt.Errorf("crop exceeded screenshot bounds")
	}

	dst := image.NewRGBA(image.Rect(0, 0, cropRect.Dx(), cropRect.Dy()))
	draw.Draw(dst, dst.Bounds(), src, cropRect.Min, draw.Src)

	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, fmt.Errorf("encoding cropped PNG: %w", err)
	}

	return out.Bytes(), nil
}

// freePort asks the OS for an available TCP port on the loopback interface.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port, nil
}

// waitForCDP polls the Chrome /json/version endpoint until it responds, Chrome
// exits prematurely, or 15 seconds elapse.
func waitForCDP(ctx context.Context, client *http.Client, debugURL string, procDone <-chan error, procExited *bool, stderrBuf *limitedBuffer) error {
	versionURL := debugURL + "/json/version"

	probe := func() bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, versionURL, nil)
		if err != nil {
			return false
		}
		resp, err := client.Do(req)
		if err != nil {
			return false
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}

	if probe() {
		return nil
	}

	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled waiting for CDP: %w", ctx.Err())
		case exitErr := <-procDone:
			if procExited != nil {
				*procExited = true
			}
			stderr := ""
			if stderrBuf != nil {
				stderr = strings.TrimSpace(stderrBuf.String())
			}
			if stderr != "" {
				return fmt.Errorf("Chrome exited prematurely (%v): %s", exitErr, stderr)
			}
			return fmt.Errorf("Chrome exited prematurely: %v", exitErr)
		case <-deadline.C:
			return fmt.Errorf("timeout waiting for Chrome CDP endpoint")
		case <-ticker.C:
			if probe() {
				return nil
			}
		}
	}
}

// getPageWSURL fetches /json from the Chrome debug endpoint and returns the
// WebSocket debugger URL of the first page target.
func getPageWSURL(ctx context.Context, client *http.Client, debugURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, debugURL+"/json", nil)
	if err != nil {
		return "", fmt.Errorf("creating targets request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetching targets: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading targets response: %w", err)
	}

	var targets []struct {
		Type                 string `json:"type"`
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &targets); err != nil {
		return "", fmt.Errorf("parsing targets: %w", err)
	}

	for _, t := range targets {
		if t.Type == "page" && t.WebSocketDebuggerURL != "" {
			return t.WebSocketDebuggerURL, nil
		}
	}

	return "", fmt.Errorf("no page target found in Chrome debugging targets")
}
