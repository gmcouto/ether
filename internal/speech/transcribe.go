// Package speech sends audio to an OpenAI-compatible transcription endpoint
// (Whisper and the servers that speak its API). Callers invoke it only after
// a viewer asks for a subtitle track.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/braedonsaunders/ether/internal/frontend/kit/subtext"
	"github.com/braedonsaunders/ether/internal/textclip"
)

// Client talks to /audio/transcriptions.
type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	HTTP    *http.Client
}

// Endpoint is the transcription URL for an owner-entered base.
// "http://host:1234" and "http://host:1234/v1" both work.
func Endpoint(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	switch {
	case base == "":
		return ""
	case strings.HasSuffix(base, "/audio/transcriptions"):
		return base
	case strings.HasSuffix(base, "/v1"):
		return base + "/audio/transcriptions"
	default:
		return base + "/v1/audio/transcriptions"
	}
}

func (c Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// Transcribe posts one audio file and returns a WebVTT document built from
// the server's timed cues. It asks for verbose_json + timestamp_granularities[]
// first and groups the per-word timestamps into cues itself: that is the only
// transcription format that survives an AI gateway's pass-through (omniroute
// rejects vtt/srt/text responses on its quality check), and whisper.cpp,
// parakeet.cpp and the OpenAI endpoints all speak it. When an endpoint
// rejects verbose_json, it falls back once to response_format=vtt for the
// servers that render that natively. filename is the multipart name.
func (c Client) Transcribe(ctx context.Context, audio io.Reader, filename, language string) (string, error) {
	url := Endpoint(c.BaseURL)
	if url == "" || strings.TrimSpace(c.Model) == "" {
		return "", fmt.Errorf("speech-to-text endpoint and model are required")
	}
	if filename == "" {
		filename = "audio.wav"
	}
	data, err := io.ReadAll(io.LimitReader(audio, maxAudioBytes))
	if err != nil {
		return "", err
	}
	text, err := c.transcribeBytes(ctx, url, data, filename, language, "verbose_json", true)
	if err != nil && formatRejected(err) {
		text, err = c.transcribeBytes(ctx, url, data, filename, language, "vtt", false)
	}
	return text, err
}

// maxAudioBytes bounds one transcribed piece (10 minutes of 16 kHz mono s16
// is about 19 MiB; splitWAV never hands us more).
const maxAudioBytes = 64 << 20

// formatRejected reports whether a transcription error is the server saying
// it does not implement the requested response_format, so that switching
// formats is worth one retry.
func formatRejected(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "response_format") || strings.Contains(msg, "response format")
}

// transcribeBytes uploads one audio piece and returns subtitle text. Format
// is "vtt" or "verbose_json"; words asks for timestamp_granularities[]=word
// alongside verbose_json.
func (c Client) transcribeBytes(ctx context.Context, url string, data []byte, filename, language, format string, words bool) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := part.Write(data); err != nil {
		return "", err
	}
	if err := w.WriteField("model", c.Model); err != nil {
		return "", err
	}
	if err := w.WriteField("response_format", format); err != nil {
		return "", err
	}
	if words {
		// timestamp_granularities[]=word asks for per-word timestamps. Some
		// servers (whisper.cpp) put the words on each segment; parakeet.cpp
		// returns them at the top level. parseVerboseJSON accepts both.
		if err := w.WriteField("timestamp_granularities[]", "word"); err != nil {
			return "", err
		}
	}
	if language = strings.TrimSpace(language); language != "" {
		if err := w.WriteField("language", language); err != nil {
			return "", err
		}
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if key := strings.TrimSpace(c.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	const maxResponseBytes = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var api struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &api) == nil && api.Error.Message != "" {
			return "", fmt.Errorf("speech-to-text: %s", api.Error.Message)
		}
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = textclip.Bytes(msg, 300)
		}
		if msg == "" {
			msg = resp.Status
		}
		return "", fmt.Errorf("speech-to-text: %s", msg)
	}
	if len(raw) > maxResponseBytes {
		return "", fmt.Errorf("speech-to-text response is too large")
	}
	if format == "verbose_json" {
		cues, err := parseVerboseJSON(raw)
		if err != nil {
			return "", err
		}
		return subtext.RenderVTT(cues), nil
	}
	return strings.TrimSpace(string(raw)), nil
}

// TranscribeFile sends a wav, splitting it into 10-minute pieces when it is
// larger than one request should carry, and returns one WebVTT document.
func (c Client) TranscribeFile(ctx context.Context, wavPath, language string) (string, error) {
	chunks, cleanup, err := splitWAV(wavPath, 10*time.Minute)
	if err != nil {
		return "", err
	}
	defer cleanup()
	var cues []subtext.Cue
	for _, ch := range chunks {
		f, err := os.Open(ch.path)
		if err != nil {
			return "", err
		}
		text, err := c.Transcribe(ctx, f, "audio.wav", language)
		f.Close()
		if err != nil {
			return "", err
		}
		part, err := subtext.ParseCueDocument(text)
		if err != nil {
			return "", fmt.Errorf("speech-to-text returned invalid subtitles: %w", err)
		}
		cues = append(cues, cuesOnPlaybackClock(part, ch)...)
	}
	if len(cues) == 0 {
		return "", fmt.Errorf("speech-to-text returned no timed cues")
	}
	return subtext.RenderVTT(cues), nil
}
