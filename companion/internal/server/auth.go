package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
)

const (
	// MinTokenLength requires at least 16 characters so weak LAN tokens are rejected.
	MinTokenLength = 16
	tokenBytes     = 32
)

// ErrTokenExists indicates a token file already exists and overwrite was false.
var ErrTokenExists = errors.New("device token file already exists")

// GenerateToken returns a cryptographically random 256-bit hex device token.
func GenerateToken() (string, error) {
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// ValidateToken ensures a LAN device token is non-empty, long enough, and has
// no whitespace or control characters.
func ValidateToken(token string) error {
	if len(token) < MinTokenLength {
		return fmt.Errorf("device token must be at least %d characters", MinTokenLength)
	}
	for _, r := range token {
		if r <= 0x20 || r == 0x7f {
			return errors.New("device token must not contain whitespace or control characters")
		}
	}
	return nil
}

// DefaultTokenPath returns ~/.config/emerald/device.token.
func DefaultTokenPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", "emerald", "device.token"), nil
}

// LoadTokenFile reads and validates a device token from path.
func LoadTokenFile(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(raw))
	if err := ValidateToken(token); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return token, nil
}

// WriteTokenFile saves token to path with 0600 permissions inside a 0700
// directory. When overwrite is false, existing files are left untouched.
func WriteTokenFile(path, token string, overwrite bool) error {
	if err := ValidateToken(token); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create token directory: %w", err)
	}
	if !overwrite {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return ErrTokenExists
			}
			return err
		}
		_, writeErr := f.WriteString(token + "\n")
		closeErr := f.Close()
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(token+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// VerifyBearer performs a constant-time check of an Authorization header
// against the expected Bearer token.
func VerifyBearer(authHeader, expected string) bool {
	if expected == "" {
		return false
	}
	const prefix = "Bearer "
	if !strings.HasPrefix(authHeader, prefix) {
		return false
	}
	provided := authHeader[len(prefix):]
	if len(provided) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) == 1
}

// FirstLANIPv4 returns a best-effort non-loopback private IPv4 address for
// printing a helpful connection hint when starting in --lan mode.
func FirstLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
				return ip4.String()
			}
		}
	}
	return ""
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
