package grafana

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const defaultSignatureHeader = "X-Grafana-Alerting-Signature"

// Verifier checks Grafana webhook HMAC-SHA256 signatures and optional timestamps.
type Verifier struct {
	Secret          string
	SignatureHeader string
	TimestampHeader string
	MaxSkew         time.Duration
	Now             func() time.Time
}

// Verify checks the request signature over the raw body, or over
// timestamp+":"+body when a timestamp header is configured.
func (v Verifier) Verify(headers http.Header, body []byte) error {
	signatureHeader := v.SignatureHeader
	if signatureHeader == "" {
		signatureHeader = defaultSignatureHeader
	}

	signature := strings.TrimSpace(headers.Get(signatureHeader))
	if signature == "" {
		return fmt.Errorf("verify grafana signature: missing %s header", signatureHeader)
	}
	provided, err := hex.DecodeString(signature)
	if err != nil {
		return fmt.Errorf("verify grafana signature: malformed hex in %s header: %w", signatureHeader, err)
	}

	message := body
	if v.TimestampHeader != "" {
		timestampHeader := headers.Get(v.TimestampHeader)
		if strings.TrimSpace(timestampHeader) == "" {
			return fmt.Errorf("verify grafana signature: missing %s header", v.TimestampHeader)
		}
		seconds, err := strconv.ParseInt(strings.TrimSpace(timestampHeader), 10, 64)
		if err != nil {
			return fmt.Errorf("verify grafana signature: invalid %s header: %w", v.TimestampHeader, err)
		}
		now := time.Now()
		if v.Now != nil {
			now = v.Now()
		}
		skew := now.Sub(time.Unix(seconds, 0))
		if skew < 0 {
			skew = -skew
		}
		if skew > v.MaxSkew {
			return fmt.Errorf("verify grafana signature: %s timestamp outside allowed skew", v.TimestampHeader)
		}

		signed := make([]byte, 0, len(timestampHeader)+1+len(body))
		signed = append(signed, timestampHeader...)
		signed = append(signed, ':')
		signed = append(signed, body...)
		message = signed
	}

	mac := hmac.New(sha256.New, []byte(v.Secret))
	mac.Write(message)
	expected := mac.Sum(nil)
	if !hmac.Equal(provided, expected) {
		return fmt.Errorf("verify grafana signature: signature mismatch in %s header", signatureHeader)
	}
	return nil
}
