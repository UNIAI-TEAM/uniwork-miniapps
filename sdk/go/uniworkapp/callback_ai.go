package uniworkapp

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// aiTimeout is the longest wait for the model, which UniWork itself gives 30
// seconds.
const aiTimeout = 35 * time.Second

// Question is what the app asks UniWork's AI model. The two texts take 32 KB
// together.
type Question struct {
	Prompt string `json:"prompt"`
	// System says how the app wants the answer. It does not replace UniWork's
	// own rules.
	System string `json:"system,omitempty"`
}

// Completion is the model's answer.
type Completion struct {
	// Text can be empty.
	Text string
	// Truncated says that the answer stopped at the greatest length and is not
	// whole.
	Truncated bool
}

// AIComplete asks UniWork's AI model one question, five at most while an action
// runs. It needs the permission ai.complete. The error is a *CallbackError
// unless ctx ended.
func (c *Callback) AIComplete(ctx context.Context, question Question) (*Completion, error) {
	body, err := json.Marshal(question)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Text      *string `json:"text"`
		Truncated *bool   `json:"truncated"`
	}
	if err := c.send(ctx, aiTimeout, http.MethodPost, "/ai/complete", body, &answer); err != nil {
		return nil, err
	}
	if answer.Text == nil || answer.Truncated == nil {
		return nil, unexpectedAnswer(http.StatusOK)
	}
	return &Completion{Text: *answer.Text, Truncated: *answer.Truncated}, nil
}
