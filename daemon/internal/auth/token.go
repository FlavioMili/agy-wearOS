package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// DefaultTokenPath returns `~/.config/agy-watch/token`.
func DefaultTokenPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "agy-watch", "token"), nil
}

// LoadOrCreateToken loads an existing bearer token from path or generates and persists a new 256-bit token.
func LoadOrCreateToken(path string, regenerate bool) (string, error) {
	if strings.TrimSpace(path) == "" {
		var err error
		path, err = DefaultTokenPath()
		if err != nil {
			return "", err
		}
	}

	if !regenerate {
		if raw, err := os.ReadFile(path); err == nil {
			tok := strings.TrimSpace(string(raw))
			if len(tok) >= 32 {
				return tok, nil
			}
		}
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: failed to generate random token: %w", err)
	}
	tok := hex.EncodeToString(buf)

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("auth: failed to create config dir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(tok+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("auth: failed to write token: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("auth: failed to commit token: %w", err)
	}
	return tok, nil
}

// VerifyRequest validates either `Authorization: Bearer <token>` or `?token=<token>` in constant time.
func VerifyRequest(r *http.Request, expectedToken string) error {
	if expectedToken == "" {
		return errors.New("server token not configured")
	}
	candidate := ""
	if hdr := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(hdr), "bearer ") {
		candidate = strings.TrimSpace(hdr[7:])
	}
	if candidate == "" {
		candidate = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if len(candidate) != len(expectedToken) ||
		subtle.ConstantTimeCompare([]byte(candidate), []byte(expectedToken)) != 1 {
		return errors.New("invalid or missing bearer token")
	}
	return nil
}

// DetectPreferredHost picks the best reachable address for phone pairing:
// 1. Tailscale CGNAT IPv4 (100.64.0.0/10) if available
// 2. First non-loopback private LAN IPv4
// 3. 127.0.0.1 fallback (for `adb reverse tcp:8765 tcp:8765`)
func DetectPreferredHost() string {
	_, tailscaleCIDR, _ := net.ParseCIDR("100.64.0.0/10")
	var lanFallback string

	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() {
				continue
			}
			if tailscaleCIDR != nil && tailscaleCIDR.Contains(ip4) {
				return ip4.String()
			}
			if lanFallback == "" && ip4.IsPrivate() {
				lanFallback = ip4.String()
			}
		}
	}
	if lanFallback != "" {
		return lanFallback
	}
	return "127.0.0.1"
}
