package speech

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"bot/internal/config"
	"bot/internal/ports"
)

func TestPiperServiceSynthesize(t *testing.T) {
	for _, tt := range []struct {
		name, text, voice string
		status            int
		body              []byte
		wantErr           error
	}{
		{"русский", "Как называется столица России?", "ru", http.StatusOK, fixtureOpus(), nil},
		{"английский", "The capital of Russia is Moscow.", "en", http.StatusOK, fixtureOpus(), nil},
		{"сбой сервиса", "The capital of Russia is Moscow.", "en", http.StatusServiceUnavailable, []byte("private text"), errPiper},
		{"повреждённая запись", "The capital of Russia is Moscow.", "en", http.StatusOK, []byte("invalid"), errVoiceData},
		{"слишком большая запись", "The capital of Russia is Moscow.", "en", http.StatusOK, make([]byte, maxVoiceBytes+1), errVoiceSize},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Text  string `json:"text"`
					Voice string `json:"voice"`
				}
				err := json.NewDecoder(r.Body).Decode(&request)
				if err != nil || r.Method != http.MethodPost || r.URL.Path != "/synthesize" ||
					request.Text != tt.text || request.Voice != tt.voice {
					t.Errorf("запрос синтеза: %+v, %v", request, err)
				}

				w.WriteHeader(tt.status)
				_, _ = w.Write(tt.body)
			}))
			defer server.Close()

			piper := NewPiper(config.Speech{PiperURL: server.URL})
			got, err := piper.Synthesize(t.Context(), tt.text)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ошибка: %v, ожидалась %v", err, tt.wantErr)
			}

			if tt.wantErr == nil && !bytes.Equal(got, tt.body) {
				t.Fatal("полученная запись отличается от ответа Piper")
			}
		})
	}
}

func TestPiperServiceRejectsExternalAddress(t *testing.T) {
	piper := NewPiper(config.Speech{PiperURL: "http://example.org:17839"})
	_, err := piper.Synthesize(t.Context(), "The capital of Russia is Moscow.")
	if !errors.Is(err, ports.ErrAudioConfiguration) {
		t.Fatalf("внешний адрес Piper: %v", err)
	}
}

func TestPiperServiceUsesOneSlot(t *testing.T) {
	piper := NewPiper(config.Speech{PiperURL: "http://127.0.0.1:17839"})
	piper.service.slot <- struct{}{}

	_, err := piper.Synthesize(t.Context(), "The capital of Russia is Moscow.")
	if !errors.Is(err, ports.ErrAudioUnavailable) {
		t.Fatalf("переполненный синтез: %v", err)
	}
}
