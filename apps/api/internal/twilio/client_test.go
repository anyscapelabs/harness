package twilio

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"argus-harness/apps/api/internal/config"
)

func TestSendWhatsApp(t *testing.T) {
	var got url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"sid":"SM123"}`)
	}))
	defer server.Close()
	client := New(config.Config{
		TwilioAccountSID:   "AC123",
		TwilioAuthToken:    "secret",
		TwilioWhatsAppFrom: "whatsapp:+15550001111",
	})
	client.baseURL = server.URL
	sid, err := client.SendWhatsApp(context.Background(), "+27821234567", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if sid != "SM123" {
		t.Fatalf("unexpected sid: %q", sid)
	}
	if got.Get("From") != "whatsapp:+15550001111" || got.Get("To") != "whatsapp:+27821234567" || got.Get("Body") != "hello" {
		t.Fatalf("unexpected form: %v", got)
	}
}

func TestPlaceCall(t *testing.T) {
	var got url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = r.PostForm
		_, _ = io.WriteString(w, `{"sid":"CA123"}`)
	}))
	defer server.Close()
	client := New(config.Config{
		TwilioAccountSID: "AC123",
		TwilioAuthToken:  "secret",
		TwilioVoiceFrom:  "+15550001111",
	})
	client.baseURL = server.URL
	sid, err := client.PlaceCall(context.Background(), "+27821234567", "Argus <test>")
	if err != nil {
		t.Fatal(err)
	}
	if sid != "CA123" {
		t.Fatalf("unexpected sid: %q", sid)
	}
	if got.Get("To") != "+27821234567" || got.Get("From") != "+15550001111" {
		t.Fatalf("unexpected form: %v", got)
	}
	if got.Get("Twiml") == "" || !strings.Contains(got.Get("Twiml"), "&lt;test&gt;") {
		t.Fatalf("unexpected twiml: %q", got.Get("Twiml"))
	}
}
