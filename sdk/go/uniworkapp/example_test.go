package uniworkapp_test

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/UNIAI-TEAM/uniwork-miniapps/sdk/go/uniworkapp"
)

func Example() {
	app := uniworkapp.New(uniworkapp.Options{
		Secrets: []string{os.Getenv("UNIWORK_SIGNING_SECRET")},
		Actions: map[string]uniworkapp.Action{
			"approve_order": {Kind: uniworkapp.Write, Run: approveOrder},
		},
	})
	http.Handle("/uniwork/", app)
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func approveOrder(ctx context.Context, r *uniworkapp.Request) (any, error) {
	var in struct{ Code string }
	if err := r.Decode(&in); err != nil {
		return nil, err
	}
	if in.Code == "" {
		return nil, &uniworkapp.Refusal{Code: "no_order", Message: "Choose an order first."}
	}
	return map[string]string{"status": "approved"}, nil
}
