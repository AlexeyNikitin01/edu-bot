package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"

	"bot/internal/ports"
)

type piperService struct {
	endpoint string
	client   *http.Client
	slot     chan struct{}
}

func newPiperService(address string) *piperService {
	service := &piperService{
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		slot:   make(chan struct{}, 1),
	}
	base, err := url.Parse(address)
	if err == nil && base.Scheme == "http" && net.ParseIP(base.Hostname()).IsLoopback() &&
		base.User == nil && !base.ForceQuery && base.RawQuery == "" && base.Fragment == "" &&
		(base.Path == "" || base.Path == "/") {
		service.endpoint = base.JoinPath("synthesize").String()
	}

	return service
}

func (s *piperService) synthesize(ctx context.Context, text, language string) ([]byte, error) {
	if s.endpoint == "" {
		return nil, ports.ErrAudioConfiguration
	}

	select {
	case s.slot <- struct{}{}:
		defer func() { <-s.slot }()
	default:
		return nil, ports.ErrAudioUnavailable
	}

	payload, err := json.Marshal(struct {
		Text  string `json:"text"`
		Voice string `json:"voice"`
	}{Text: text, Voice: language})
	if err != nil {
		return nil, errPiper
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errPiper
	}

	req.Header.Set("Content-Type", "application/json")
	reply, err := s.client.Do(req)
	if err != nil {
		return nil, errors.Join(errPiper, ctx.Err())
	}
	defer reply.Body.Close()

	if reply.StatusCode != http.StatusOK {
		return nil, errPiper
	}

	data, err := io.ReadAll(io.LimitReader(reply.Body, maxVoiceBytes+1))
	if err != nil {
		return nil, errors.Join(errPiper, ctx.Err())
	}

	if len(data) > maxVoiceBytes {
		return nil, errVoiceSize
	}

	if !oggOpus(data) {
		return nil, errVoiceData
	}

	return data, nil
}
