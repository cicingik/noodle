package orderx

import (
	"testing"

	"github.com/poteto/noodle/config"
	"github.com/poteto/noodle/internal/taskreg"
)

// NormalizeAndValidateOrders writes back the trimmed ID ("finding #8 - prevent
// dedupe bypass") into a local copy, but returns the untouched input when no
// other normalization fired, so a padded scheduler ID reaches orders.json.
func TestBughuntPaddedIDSurvivesPromotionPipeline(t *testing.T) {
	compact, err := ParseCompactOrders([]byte(`{"orders":[{"id":"42 ","stages":[{"prompt":"do it"}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := ExpandCompactOrders(compact)
	if err != nil {
		t.Fatal(err)
	}
	got, changed, err := NormalizeAndValidateOrders(expanded, taskreg.Registry{}, config.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	if got.Orders[0].ID != "42" {
		t.Fatalf("changed=%v id=%q, want trimmed \"42\"", changed, got.Orders[0].ID)
	}
}
