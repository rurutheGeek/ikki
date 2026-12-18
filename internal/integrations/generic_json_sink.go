package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/rurutheGeek/ikki/internal/store"
	"github.com/rurutheGeek/ikki/internal/transfer"
)

// GenericJSONSink receives Ryot's CompleteExport JSON and imports all of it,
// as Ryot does: history, ratings and reviews, lists, series and people.
type GenericJSONSink struct{}

func NewGenericJSONSink() *GenericJSONSink { return &GenericJSONSink{} }

func (GenericJSONSink) Provider() string { return "generic_json_sink" }

func (GenericJSONSink) Fields() []Field { return nil }

// Parse is not used: the whole document is imported by Import.
func (GenericJSONSink) Parse(map[string]string, *http.Request, []byte) ([]Progress, error) {
	return nil, nil
}

func (GenericJSONSink) Import(ctx context.Context, st *store.Store, userID string, body []byte) (string, error) {
	var exp transfer.CompleteExport
	if err := json.Unmarshal(body, &exp); err != nil {
		return "", err
	}
	res, err := transfer.Apply(ctx, st, userID, exp)
	if err != nil {
		return "", err
	}
	msg := fmt.Sprintf("%d works, %d history, %d reviews", res.Metadata, res.Seen, res.Reviews)
	if len(res.Failed) > 0 {
		msg += fmt.Sprintf(", %d failed", len(res.Failed))
	}
	return msg, nil
}
