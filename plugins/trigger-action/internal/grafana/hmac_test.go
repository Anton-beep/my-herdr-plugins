package grafana

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	grafanaTestSignatureHeader = "X-Grafana-Alerting-Signature"
	grafanaTestTimestampHeader = "X-Grafana-Alerting-Timestamp"
)

func grafanaSignBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func grafanaSignTimestamp(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte(":"))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyBodyOnlySignature(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{"status":"firing","alerts":[]}`)
	verifier := Verifier{Secret: secret}

	valid := http.Header{}
	valid.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, body))
	if err := verifier.Verify(valid, body); err != nil {
		t.Fatalf("Verify() with valid body-only signature error = %v", err)
	}

	wrong := http.Header{}
	wrong.Set(grafanaTestSignatureHeader, grafanaSignBody("other-secret", body))
	if err := verifier.Verify(wrong, body); err == nil {
		t.Fatal("Verify() with wrong signature error = nil, want error")
	}

	otherBody := http.Header{}
	otherBody.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, []byte(`{"status":"resolved"}`)))
	if err := verifier.Verify(otherBody, body); err == nil {
		t.Fatal("Verify() with signature for different body error = nil, want error")
	}

	missing := http.Header{}
	if err := verifier.Verify(missing, body); err == nil {
		t.Fatal("Verify() with missing signature header error = nil, want error")
	}

	malformed := http.Header{}
	malformed.Set(grafanaTestSignatureHeader, "not-hex")
	if err := verifier.Verify(malformed, body); err == nil {
		t.Fatal("Verify() with malformed signature header error = nil, want error")
	}
}

func TestVerifyTimestampSignature(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{"alerts":[]}`)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	verifier := Verifier{
		Secret:          secret,
		TimestampHeader: grafanaTestTimestampHeader,
		MaxSkew:         5 * time.Minute,
		Now:             func() time.Time { return now },
	}

	signedHeaders := func(timestamp string) http.Header {
		headers := http.Header{}
		headers.Set(grafanaTestTimestampHeader, timestamp)
		headers.Set(grafanaTestSignatureHeader, grafanaSignTimestamp(secret, timestamp, body))
		return headers
	}

	validTimestamp := strconv.FormatInt(now.Unix(), 10)
	if err := verifier.Verify(signedHeaders(validTimestamp), body); err != nil {
		t.Fatalf("Verify() with valid timestamp signature error = %v", err)
	}

	boundaryTimestamp := strconv.FormatInt(now.Add(verifier.MaxSkew).Unix(), 10)
	if err := verifier.Verify(signedHeaders(boundaryTimestamp), body); err != nil {
		t.Fatalf("Verify() at max skew boundary error = %v", err)
	}

	staleTimestamp := strconv.FormatInt(now.Add(-verifier.MaxSkew-time.Second).Unix(), 10)
	if err := verifier.Verify(signedHeaders(staleTimestamp), body); err == nil {
		t.Fatal("Verify() with stale timestamp error = nil, want error")
	}

	futureTimestamp := strconv.FormatInt(now.Add(verifier.MaxSkew+time.Second).Unix(), 10)
	if err := verifier.Verify(signedHeaders(futureTimestamp), body); err == nil {
		t.Fatal("Verify() with future timestamp error = nil, want error")
	}

	missingTimestamp := http.Header{}
	missingTimestamp.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, body))
	if err := verifier.Verify(missingTimestamp, body); err == nil {
		t.Fatal("Verify() with missing timestamp header error = nil, want error")
	}

	badTimestamp := http.Header{}
	badTimestamp.Set(grafanaTestTimestampHeader, "not-a-unix-timestamp")
	badTimestamp.Set(grafanaTestSignatureHeader, grafanaSignTimestamp(secret, "123", body))
	if err := verifier.Verify(badTimestamp, body); err == nil {
		t.Fatal("Verify() with malformed timestamp header error = nil, want error")
	}

	wrongSignature := signedHeaders(validTimestamp)
	wrongSignature.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, body))
	if err := verifier.Verify(wrongSignature, body); err == nil {
		t.Fatal("Verify() with body-only signature in timestamp mode error = nil, want error")
	}
}

func TestVerifyUsesDefaultSignatureHeader(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{"alerts":[]}`)
	verifier := Verifier{Secret: secret}

	headers := http.Header{}
	headers.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, body))
	if err := verifier.Verify(headers, body); err != nil {
		t.Fatalf("Verify() with default signature header error = %v", err)
	}

	customVerifier := Verifier{Secret: secret, SignatureHeader: "X-Custom-Signature"}
	customHeaders := http.Header{}
	customHeaders.Set("X-Custom-Signature", grafanaSignBody(secret, body))
	if err := customVerifier.Verify(customHeaders, body); err != nil {
		t.Fatalf("Verify() with configured signature header error = %v", err)
	}

	onlyDefault := http.Header{}
	onlyDefault.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, body))
	if err := customVerifier.Verify(onlyDefault, body); err == nil {
		t.Fatal("Verify() with configured signature header error = nil for default-only header, want error")
	}
}

func TestVerifyAcceptsUppercaseHex(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{"alerts":[]}`)
	verifier := Verifier{Secret: secret}

	headers := http.Header{}
	headers.Set(grafanaTestSignatureHeader, strings.ToUpper(grafanaSignBody(secret, body)))
	if err := verifier.Verify(headers, body); err != nil {
		t.Fatalf("Verify() with uppercase hex signature error = %v", err)
	}
}
