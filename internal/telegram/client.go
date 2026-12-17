package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	token      string
	baseURL    string
	httpClient *http.Client
}

func NewClient(token, baseURL string) *Client {
	if baseURL == "" {
		baseURL = "https://api.telegram.org"
	}
	return &Client{token: token, baseURL: strings.TrimRight(baseURL, "/"), httpClient: &http.Client{Timeout: 45 * time.Second}}
}

func (c *Client) WithHTTPClient(client *http.Client) *Client {
	c.httpClient = client
	return c
}

type apiResponse struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	ErrorCode   int             `json:"error_code"`
	Parameters  *apiParameters  `json:"parameters,omitempty"`
	Result      json.RawMessage `json:"result"`
}

type apiParameters struct {
	RetryAfter int `json:"retry_after"`
}

type APIError struct {
	Code        int
	Description string
	RetryAfter  time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("telegram API error %d: %s", e.Code, e.Description)
}

func (c *Client) call(ctx context.Context, method string, request, result any) error {
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	// Do not include the constructed URL in errors: it contains the bot token.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/bot"+c.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("create Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("Telegram request timed out")
		}
		return errors.New("Telegram request failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return errors.New("read Telegram response")
	}
	var decoded apiResponse
	if err := json.Unmarshal(data, &decoded); err != nil {
		// A gateway may return HTML instead of the Bot API's JSON envelope.
		if resp.StatusCode >= 500 && resp.StatusCode < 600 {
			return &APIError{Code: resp.StatusCode, Description: http.StatusText(resp.StatusCode)}
		}
		return errors.New("invalid Telegram response")
	}
	if !decoded.OK {
		apiErr := &APIError{Code: decoded.ErrorCode, Description: decoded.Description}
		if decoded.Parameters != nil {
			apiErr.RetryAfter = time.Duration(decoded.Parameters.RetryAfter) * time.Second
		}
		return apiErr
	}
	if result != nil && len(decoded.Result) > 0 {
		return json.Unmarshal(decoded.Result, result)
	}
	return nil
}

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	IsBot    bool   `json:"is_bot"`
}

type Callback struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Update struct {
	Callback *Callback `json:"callback_query,omitempty"`
	UpdateID int64     `json:"update_id"`
	Message  *Message  `json:"message,omitempty"`
}

type Voice struct {
	FileID   string `json:"file_id"`
	Duration int    `json:"duration"`
	Size     int64  `json:"file_size"`
}

type Message struct {
	Voice      *Voice `json:"voice,omitempty"`
	From       User   `json:"from"`
	SenderChat *Chat  `json:"sender_chat,omitempty"`
	ID         int64  `json:"message_id"`
	Text       string `json:"text"`
	Chat       Chat   `json:"chat"`
}

type Chat struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

func (c *Client) GetUpdates(ctx context.Context, offset int64) ([]Update, error) {
	var updates []Update
	err := c.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": 25, "allowed_updates": []string{"message", "callback_query"},
	}, &updates)
	return updates, err
}

func (c *Client) SendMessage(ctx context.Context, chatID int64, text string) (int64, error) {
	var message Message
	err := c.call(ctx, "sendMessage", map[string]any{
		"chat_id": chatID, "text": text, "disable_web_page_preview": true,
	}, &message)
	return message.ID, err
}

func (c *Client) canManage(ctx context.Context, chat Chat, from User) (bool, error) {
	if from.ID == 0 || from.IsBot {
		return false, nil
	}
	if chat.Type == "private" {
		return chat.ID == from.ID, nil
	}
	if chat.Type != "group" && chat.Type != "supergroup" {
		return false, nil
	}
	var admins []struct {
		User User `json:"user"`
	}
	if err := c.call(ctx, "getChatAdministrators", map[string]any{"chat_id": chat.ID}, &admins); err != nil {
		return false, err
	}
	for _, a := range admins {
		if a.User.ID == from.ID {
			return true, nil
		}
	}
	return false, nil
}
