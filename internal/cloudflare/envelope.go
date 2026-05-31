package cloudflare

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type envelope struct {
	Success    bool              `json:"success"`
	Errors     []json.RawMessage `json:"errors"`
	Result     json.RawMessage   `json:"result"`
	ResultInfo *resultInfo       `json:"result_info"`
}

type resultInfo struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalPages int `json:"total_pages"`
}

func decodeEnvelope(resp *http.Response, out any) error {
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return fmt.Errorf("cloudflare rate limited (HTTP 429)")
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	if !env.Success {
		return fmt.Errorf("cloudflare API error: %s", string(body))
	}
	if out == nil {
		return nil
	}
	if len(env.Result) == 0 {
		return nil
	}
	return json.Unmarshal(env.Result, out)
}

func decodeEnvelopeList(resp *http.Response) ([]json.RawMessage, *resultInfo, error) {
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, nil, fmt.Errorf("cloudflare rate limited (HTTP 429)")
	}
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, nil, err
	}
	if !env.Success {
		return nil, nil, fmt.Errorf("cloudflare API error: %s", string(body))
	}
	var items []json.RawMessage
	if len(env.Result) > 0 && env.Result[0] == '[' {
		if err := json.Unmarshal(env.Result, &items); err != nil {
			return nil, nil, err
		}
	}
	return items, env.ResultInfo, nil
}
