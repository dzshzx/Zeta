package phonewake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/dzshzx/Zeta/helper/internal/fsutil"
)

const subUsage = "usage: zeta-helper phone-wake <hub|agent|send> [flags]"

// Run 执行 zeta-helper phone-wake 子命令（hub / agent / send），返回进程退出码。
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, subUsage)
		return 1
	}
	switch args[0] {
	case "hub":
		return runHubCLI(args[1:], stderr)
	case "agent":
		return runAgentCLI(args[1:], stderr)
	case "send":
		return runSendCLI(args[1:], stdout, stderr)
	default:
		fmt.Fprintln(stderr, subUsage)
		return 1
	}
}

func runHubCLI(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("phone-wake hub", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", "", "TCP address for phone wake agents (e.g. 0.0.0.0:19876)")
	control := fs.String("control", DefaultControlAddr, "loopback HTTP control address")
	tokenFile := fs.String("token-file", "", "shared auth token file path (0600)")
	heartbeat := fs.Duration("heartbeat", DefaultHeartbeat, "expected agent heartbeat interval")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	token, err := LoadTokenFile(*tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, "phone-wake hub:", err)
		return 1
	}
	logger := log.New(stderr, "", log.LstdFlags)
	hub, err := StartHub(HubOptions{
		ListenAddr:  *listen,
		ControlAddr: *control,
		Token:       token,
		Heartbeat:   *heartbeat,
		Logger:      logger,
	})
	if err != nil {
		fmt.Fprintln(stderr, "phone-wake hub:", err)
		return 1
	}
	defer hub.Close()
	logger.Printf("phonewake hub: listening tcp=%s control=%s", hub.ListenAddr(), hub.ControlAddr())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	return 0
}

func runAgentCLI(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("phone-wake agent", flag.ContinueOnError)
	fs.SetOutput(stderr)
	server := fs.String("server", "", "host wake hub TCP address (e.g. host:19876)")
	tokenFile := fs.String("token-file", "", "shared auth token file path (0600)")
	pkg := fs.String("package", "com.dzshzx.zeta", "Android package name to wake")
	deviceID := fs.String("device-id", "", "optional stable Zeta device_id")
	heartbeat := fs.Duration("heartbeat", DefaultHeartbeat, "heartbeat ping interval")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	token, err := LoadTokenFile(*tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, "phone-wake agent:", err)
		return 1
	}
	logger := log.New(stderr, "", log.LstdFlags)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := RunAgent(ctx, AgentOptions{
		ServerAddr: *server,
		Token:      token,
		DeviceID:   *deviceID,
		Package:    *pkg,
		Heartbeat:  *heartbeat,
		Logger:     logger,
	}); err != nil {
		fmt.Fprintln(stderr, "phone-wake agent:", err)
		return 1
	}
	return 0
}

func runSendCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("phone-wake send", flag.ContinueOnError)
	fs.SetOutput(stderr)
	control := fs.String("control", DefaultControlAddr, "loopback HTTP control address")
	tokenFile := fs.String("token-file", "", "shared auth token file path (0600)")
	deviceID := fs.String("device-id", "", "target phone device_id (defaults to ZETA_PHONE_DEVICE_ID)")
	duration := fs.Int("duration", DefaultWakeDurationSec, "wake lease duration in seconds (15..600)")
	timeout := fs.Duration("timeout", 8*time.Second, "HTTP request timeout")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	token, err := LoadTokenFile(*tokenFile)
	if err != nil {
		fmt.Fprintln(stderr, "phone-wake send:", err)
		return 1
	}
	targetID := strings.TrimSpace(*deviceID)
	if targetID == "" {
		targetID = strings.TrimSpace(os.Getenv("ZETA_PHONE_DEVICE_ID"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	wokeID, err := SendWake(ctx, *control, token, targetID, *duration)
	if err != nil {
		fmt.Fprintln(stderr, "phone-wake send:", err)
		return 1
	}
	fmt.Fprintf(stdout, "woke %s\n", wokeID)
	return 0
}

// SendWake 向本机回环控制口发送一次唤醒请求，成功返回被唤醒的设备标识。
func SendWake(ctx context.Context, controlAddr, token, deviceID string, durationSec int) (string, error) {
	if !fsutil.IsLoopbackAddr(controlAddr) {
		return "", fmt.Errorf("control address must be loopback, got %q", controlAddr)
	}
	payload, err := json.Marshal(map[string]any{
		"device_id":    strings.TrimSpace(deviceID),
		"duration_sec": ClampDurationSec(durationSec),
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+controlAddr+"/wake", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var res struct {
		OK       bool   `json:"ok"`
		DeviceID string `json:"device_id"`
		Error    string `json:"error"`
	}
	_ = json.Unmarshal(body, &res)
	if resp.StatusCode != http.StatusOK || !res.OK {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = strings.TrimSpace(string(body))
		}
		if msg == "" {
			msg = resp.Status
		}
		return res.DeviceID, errors.New(msg)
	}
	return res.DeviceID, nil
}
