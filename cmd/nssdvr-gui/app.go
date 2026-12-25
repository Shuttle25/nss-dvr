package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nssdvr/pkg/dvr"
)

// proxyEntry holds the HTTP server and port for a single channel's live proxy.
type proxyEntry struct {
	server *http.Server
	port   int
}

// App is the Wails backend — all exported methods are callable from the frontend.
type App struct {
	ctx     context.Context
	mu      sync.Mutex
	client  *dvr.Client
	proxies map[int]*proxyEntry
	log     *log.Logger
	logFile *os.File
}

// NewApp creates a new App instance with file logging.
func NewApp() *App {
	a := &App{
		proxies: make(map[int]*proxyEntry),
	}
	a.initLogger()
	return a
}

func (a *App) initLogger() {
	home, _ := os.UserHomeDir()
	logDir := filepath.Join(home, ".nssdvr")
	os.MkdirAll(logDir, 0755)
	logPath := filepath.Join(logDir, "nssdvr.log")

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		a.log = log.New(os.Stderr, "[nssdvr] ", log.LstdFlags)
		return
	}
	a.logFile = f
	a.log = log.New(f, "", log.LstdFlags)
	a.log.Println("=== NSS DVR GUI started ===")
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) shutdown(_ context.Context) {
	a.Disconnect()
	if a.logFile != nil {
		a.log.Println("=== NSS DVR GUI stopped ===")
		a.logFile.Close()
	}
}

// friendlyError converts technical errors into human-readable messages.
func (a *App) friendlyError(action string, err error) error {
	msg := err.Error()
	a.log.Printf("ERROR [%s]: %s", action, msg)

	switch {
	case strings.Contains(msg, "i/o timeout"):
		return fmt.Errorf("Device not responding (%s). Check the IP address and network reachability.", action)
	case strings.Contains(msg, "connection refused"):
		return fmt.Errorf("Connection refused. Check the port and that the device is powered on.")
	case strings.Contains(msg, "no such host"):
		return fmt.Errorf("Host not found. Check the IP address.")
	case strings.Contains(msg, "network is unreachable"):
		return fmt.Errorf("Network unreachable. Check your network connection.")
	case strings.Contains(msg, "401") || strings.Contains(msg, "Unauthorized"):
		return fmt.Errorf("Invalid username or password.")
	case strings.Contains(msg, "context deadline exceeded"):
		return fmt.Errorf("Timed out (%s). The device is not responding.", action)
	default:
		return fmt.Errorf("%s: %s", action, msg)
	}
}

// Connect creates a DVR client and verifies connectivity.
func (a *App) Connect(host string, port int, user, pass string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.client != nil {
		a.client.Close()
	}

	a.log.Printf("Connecting to %s:%d user=%s", host, port, user)

	c, err := dvr.New(dvr.Config{
		Host:     host,
		Port:     port,
		Username: user,
		Password: pass,
	})
	if err != nil {
		return a.friendlyError("Connection", err)
	}
	a.client = c
	a.log.Printf("Client created for %s:%d", host, port)
	return nil
}

// Disconnect closes the client and stops any running proxies.
func (a *App) Disconnect() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.stopAllProxiesLocked()
	if a.client != nil {
		a.log.Println("Disconnecting")
		a.client.Close()
		a.client = nil
	}
	return nil
}

// IsConnected returns true if a client is active.
func (a *App) IsConnected() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.client != nil
}

// GetStatus returns device status.
func (a *App) GetStatus() (*dvr.Status, error) {
	a.mu.Lock()
	c := a.client
	a.mu.Unlock()

	if c == nil {
		return nil, fmt.Errorf("Not connected to the device")
	}

	a.log.Println("Requesting device status...")
	s, err := c.Status()
	if err != nil {
		return nil, a.friendlyError("Status", err)
	}
	a.log.Printf("Status OK: serial=%s channels=%d", s.DeviceInfo.Serial, s.DeviceInfo.Channels)
	return s, nil
}

// GetLogPath returns the path to the log file.
func (a *App) GetLogPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".nssdvr", "nssdvr.log")
}

// GetRecentLogs returns the last N lines from the log file.
func (a *App) GetRecentLogs(n int) (string, error) {
	logPath := a.GetLogPath()
	data, err := os.ReadFile(logPath)
	if err != nil {
		return "", fmt.Errorf("Log file not found")
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n"), nil
}

// StartLiveProxy starts a local HTTP proxy for the live stream on the given channel.
// If a proxy is already running for that channel, it is stopped first.
func (a *App) StartLiveProxy(channel int, streamType int) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.client == nil {
		return 0, fmt.Errorf("Not connected to the device")
	}

	// Stop existing proxy for this channel if any.
	a.stopChannelProxyLocked(channel)

	st := dvr.StreamMain
	if streamType == 1 {
		st = dvr.StreamSub
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, a.friendlyError("Live proxy", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port

	handler := a.client.LiveProxyHandler(channel, st)
	srv := &http.Server{Handler: handler}
	go srv.Serve(listener)

	a.proxies[channel] = &proxyEntry{server: srv, port: port}
	a.log.Printf("Live proxy started: channel=%d port=%d", channel, port)
	return port, nil
}

// StopLiveProxy stops ALL running live proxies.
func (a *App) StopLiveProxy() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopAllProxiesLocked()
	a.log.Println("All live proxies stopped")
	return nil
}

// StopChannelProxy stops the live proxy for a specific channel.
func (a *App) StopChannelProxy(channel int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopChannelProxyLocked(channel)
	a.log.Printf("Live proxy stopped for channel=%d", channel)
	return nil
}

// GetProxyPort returns the proxy port for channel 0 (backward compat), or 0 if not running.
func (a *App) GetProxyPort() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e, ok := a.proxies[0]; ok {
		return e.port
	}
	return 0
}

// GetAllProxyPorts returns a channel->port mapping for all running proxies.
func (a *App) GetAllProxyPorts() map[int]int {
	a.mu.Lock()
	defer a.mu.Unlock()
	result := make(map[int]int, len(a.proxies))
	for ch, e := range a.proxies {
		result[ch] = e.port
	}
	return result
}

// StartAllProxies starts live proxies for channels 0-3 and returns the channel->port mapping.
func (a *App) StartAllProxies(streamType int) (map[int]int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.client == nil {
		return nil, fmt.Errorf("Not connected to the device")
	}

	st := dvr.StreamMain
	if streamType == 1 {
		st = dvr.StreamSub
	}

	// Stop all existing proxies first.
	a.stopAllProxiesLocked()

	ports := make(map[int]int, 4)
	for ch := 0; ch < 4; ch++ {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			// Stop any proxies we already started in this call.
			a.stopAllProxiesLocked()
			return nil, a.friendlyError(fmt.Sprintf("Live proxy channel %d", ch), err)
		}
		port := listener.Addr().(*net.TCPAddr).Port

		handler := a.client.LiveProxyHandler(ch, st)
		srv := &http.Server{Handler: handler}
		go srv.Serve(listener)

		a.proxies[ch] = &proxyEntry{server: srv, port: port}
		ports[ch] = port
		a.log.Printf("Live proxy started: channel=%d port=%d", ch, port)
	}

	a.log.Printf("All 4 live proxies started: %v", ports)
	return ports, nil
}

// stopChannelProxyLocked stops the proxy for a single channel. Must be called with mu held.
func (a *App) stopChannelProxyLocked(channel int) {
	if e, ok := a.proxies[channel]; ok {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		e.server.Shutdown(ctx)
		delete(a.proxies, channel)
	}
}

// stopAllProxiesLocked stops all running proxies. Must be called with mu held.
func (a *App) stopAllProxiesLocked() {
	for ch := range a.proxies {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		a.proxies[ch].server.Shutdown(ctx)
		cancel()
	}
	a.proxies = make(map[int]*proxyEntry)
}

// SearchRecordings searches for recorded files in the given time range.
func (a *App) SearchRecordings(channel int, startISO, endISO string) (*dvr.SearchResult, error) {
	a.mu.Lock()
	c := a.client
	a.mu.Unlock()

	if c == nil {
		return nil, fmt.Errorf("Not connected to the device")
	}

	start, err := time.Parse(time.RFC3339, startISO)
	if err != nil {
		return nil, fmt.Errorf("Invalid start date format")
	}
	_ = endISO

	a.log.Printf("Searching recordings: ch=%d %s — %s", channel, startISO, endISO)
	results, err := c.Search(context.Background(), start.Year(), int(start.Month()), start.Day(), 0)
	if err != nil {
		return nil, a.friendlyError("Search recordings", err)
	}
	a.log.Printf("Search: %d hours, %d days", len(results.Hours), len(results.Days))
	return results, nil
}

// PTZMove sends a PTZ command.
func (a *App) PTZMove(channel int, command string, speed int) error {
	a.mu.Lock()
	c := a.client
	a.mu.Unlock()

	if c == nil {
		return fmt.Errorf("Not connected to the device")
	}
	a.log.Printf("PTZ: ch=%d cmd=%s speed=%d", channel, command, speed)
	if err := c.PTZ(channel, dvr.PTZCommand(command), speed); err != nil {
		return a.friendlyError("PTZ", err)
	}
	return nil
}

// PTZStopCmd sends the PTZ stop command.
func (a *App) PTZStopCmd(channel int) error {
	a.mu.Lock()
	c := a.client
	a.mu.Unlock()

	if c == nil {
		return fmt.Errorf("Not connected to the device")
	}
	return c.PTZ(channel, dvr.PTZStop, 0)
}

// PTZPresetCmd sends a PTZ preset command (set or goto).
func (a *App) PTZPresetCmd(channel int, command string, preset int) error {
	a.mu.Lock()
	c := a.client
	a.mu.Unlock()

	if c == nil {
		return fmt.Errorf("Not connected to the device")
	}
	a.log.Printf("PTZ preset: ch=%d cmd=%s preset=%d", channel, command, preset)
	if err := c.PTZPreset(channel, dvr.PTZCommand(command), preset); err != nil {
		return a.friendlyError("PTZ Preset", err)
	}
	return nil
}
