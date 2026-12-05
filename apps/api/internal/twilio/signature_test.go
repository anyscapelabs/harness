package twilio

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"net/url"
	"testing"
)

func TestValidateSignature(t *testing.T) {
	token := "secret"
	requestURL := "https://example.com/v1/webhooks/twilio/whatsapp"
	params := url.Values{"Body": {"hello"}, "From": {"whatsapp:+27821234567"}}
	mac := hmac.New(sha1.New, []byte(token))
	mac.Write([]byte(requestURL + "Bodyhello" + "Fromwhatsapp:+27821234567"))
	signature := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !ValidateSignature(token, requestURL, params, signature) {
		t.Fatal("expected signature to validate")
	}
	if ValidateSignature(token, requestURL, params, "bad") {
		t.Fatal("expected bad signature to fail")
	}
	if !ValidateSignature("", requestURL, params, "") {
		t.Fatal("expected empty token to skip validation")
	}
}
