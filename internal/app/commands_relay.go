package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/eugenioenko/ttt/v2/internal/asynctask"
	"github.com/eugenioenko/ttt/v2/internal/command"
	"github.com/eugenioenko/ttt/v2/internal/config"
)

const (
	relayCommandID = "relay.ask"
	relayTimeout   = 60 * time.Second
)

type relayResult struct {
	content string
	model   string
}

type relayResponse struct {
	OK          bool   `json:"ok"`
	ServedModel string `json:"served_model"`
	Provider    string `json:"provider"`
	Error       string `json:"error"`
	Response    struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	} `json:"response"`
}

func registerRelayCommands(app *App) {
	app.Reg.Register(command.Command{
		ID:       relayCommandID,
		Title:    "Ask Relay",
		Keywords: []string{"ai", "relay", "prompt", "model"},
		Handler:  app.AskRelay,
	})
}

func (a *App) AskRelay() {
	a.ShowInputDialogEx("Ask Relay", "Prompt", "", "Ask", a.SendRelayPrompt)
}

func (a *App) SendRelayPrompt(prompt string) {
	endpoint, err := RelayEndpoint(a.UIConfig.RelayURL())
	if err != nil {
		a.StatusError(err.Error())
		return
	}
	if a.relayTask == nil {
		a.relayTask = NewTask[relayResult](a, asynctask.TaskOptions{})
	}
	a.relayTask.Schedule(func(ctx context.Context) (relayResult, error) {
		return PostRelay(ctx, endpoint, prompt)
	}, func(result relayResult, err error) {
		if err != nil {
			a.StatusError("relay: " + err.Error())
			return
		}
		a.NewFileFromText(result.content + "\n")
		a.StatusNotify("relay: " + result.model)
	})
}

// RelayEndpoint pins the relay to loopback. Any other host is refused.
func RelayEndpoint(raw string) (string, error) {
	if raw == "" {
		raw = config.DefaultRelayURL
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" {
		return "", fmt.Errorf("relay url must be http: %q", raw)
	}
	host := parsed.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return "", fmt.Errorf("relay must be loopback, got %q", host)
	}
	if parsed.Path == "" || parsed.Path == "/" {
		parsed.Path = "/v1/chat/completions"
	}
	return parsed.String(), nil
}

func PostRelay(ctx context.Context, endpoint, prompt string) (relayResult, error) {
	body, err := json.Marshal(map[string]any{
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	})
	if err != nil {
		return relayResult{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return relayResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: relayTimeout}
	response, err := client.Do(request)
	if err != nil {
		return relayResult{}, err
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return relayResult{}, err
	}
	if response.StatusCode != http.StatusOK {
		return relayResult{}, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	var decoded relayResponse
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return relayResult{}, err
	}
	if !decoded.OK || decoded.Error != "" {
		if decoded.Error == "" {
			decoded.Error = "no provider answered"
		}
		return relayResult{}, errors.New(decoded.Error)
	}
	if len(decoded.Response.Choices) == 0 {
		return relayResult{}, errors.New("relay response has no choices")
	}
	content := strings.TrimRight(decoded.Response.Choices[0].Message.Content, "\n")
	model := decoded.ServedModel
	if model == "" {
		model = decoded.Provider
	}
	return relayResult{content: content, model: model}, nil
}
