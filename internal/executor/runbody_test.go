package executor

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/otonielsilva/api-specter/internal/contract"
	"github.com/otonielsilva/api-specter/internal/plan"
)

// feedingPlan is the plan and the contract of the zoo's feedings: POST /feeds
// makes the feed, and POST /animals/{id}/feedings takes its id in the body, as
// feedId, and the animal in the path. quantity has the schema given.
func feedingPlan(feedID, quantity *contract.Schema) (*plan.Plan, *contract.Contract) {
	const (
		animal  = "POST /animals"
		feed    = "POST /feeds"
		feeding = "POST /animals/{id}/feedings"
	)

	p := &plan.Plan{
		Order: []string{animal, feed, feeding},
		Operations: map[string]plan.Operator{
			animal: {Enabled: true},
			feed:   {Enabled: true},
			feeding: {Enabled: true, Requires: []plan.Requirement{
				{
					Param:     "id",
					In:        plan.Path,
					Producers: []plan.Producer{{Op: animal, From: "response.body.id", Match: plan.MatchID}},
				},
				{
					Param:     "feedId",
					In:        plan.Body,
					Producers: []plan.Producer{{Op: feed, From: "response.body.id", Match: plan.MatchID}},
				},
			}},
		},
	}
	c := &contract.Contract{Operations: []contract.Operation{
		{Method: contract.POST, Path: "/animals"},
		{Method: contract.POST, Path: "/feeds"},
		{
			Method: contract.POST,
			Path:   "/animals/{id}/feedings",
			Params: []contract.Param{{In: contract.ParamInPath, Name: "id", Required: true, Schema: &contract.Schema{Type: contract.SchemaTypeInteger}}},
			Bodies: map[string]*contract.Schema{
				"application/json": object([]string{"feedId", "quantity"}, map[string]*contract.Schema{"feedId": feedID, "quantity": quantity}),
			},
			BodyRequired: true,
		},
	}}

	return p, c
}

// answers makes POST /animals answer {"id": 7}, POST /feeds answer the body
// given, and everything else 201.
func answers(feed string, feedStatus int) func(int, *http.Request) (int, string) {
	return func(_ int, r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/animals":
			return http.StatusCreated, `{"id": 7}`
		case "/feeds":
			return feedStatus, feed
		}
		return http.StatusCreated, "{}"
	}
}

// The feedId of the body is the id that POST /feeds returned, in the place the
// plan says, like the id of the path is the one POST /animals returned. The
// rest of the body is still the minimal one.
func TestRunFillsBodyProperty(t *testing.T) {
	integer := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)}

	tests := []struct {
		name  string
		feed  string // what POST /feeds answers
		code  int    // its status
		feeds *contract.Schema
		want  []string // what the server received, in order
	}{
		{
			name: "id of the feed reaches the body", feed: `{"id": 9}`, code: 201, feeds: integer,
			want: []string{"POST /animals", "POST /feeds", "POST /animals/7/feedings"},
		},
		// Like a path parameter that has no value: the operation is skipped and
		// nothing is sent, because a body without the feed only gets a 422.
		{
			name: "the feed was not created", feed: `{"id": 9}`, code: 400, feeds: integer,
			want: []string{"POST /animals", "POST /feeds"},
		},
		{
			name: "response has no id", feed: `{}`, code: 201, feeds: integer,
			want: []string{"POST /animals", "POST /feeds"},
		},
		{
			name: "id does not fit the schema", feed: `{"id": "abc"}`, code: 201, feeds: integer,
			want: []string{"POST /animals", "POST /feeds"},
		},
		// A JSON number is a float64: 9.5 is a number, but not an integer.
		{
			name: "fraction for an integer", feed: `{"id": 9.5}`, code: 201, feeds: integer,
			want: []string{"POST /animals", "POST /feeds"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, received := recordingServer(t, answers(tt.feed, tt.code))
			p, c := feedingPlan(tt.feeds, integer)

			runOne(t, srv, Config{}, p, c)

			if got := lines(received()); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("server received %q, want %q", got, tt.want)
			}
		})
	}
}

// The body that is sent has the feed id and the minimal quantity.
func TestRunBodyHasThePoolValue(t *testing.T) {
	integer := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)}
	srv, received := recordingServer(t, answers(`{"id": 9}`, 201))
	p, c := feedingPlan(integer, integer)

	runOne(t, srv, Config{}, p, c)

	hits := received()
	if len(hits) != 3 {
		t.Fatalf("server received %d requests, want 3", len(hits))
	}
	got := bodies(t, hits[2:])
	want := []map[string]any{{"feedId": 9.0, "quantity": 1.0}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v, want %v", got, want)
	}
}

// The producers of a body property are tried in the order of the plan, like
// those of a path parameter: when the first one has a value that does not fit
// the schema, the next one gives the value.
func TestRunBodyPropertyFromTheNextProducer(t *testing.T) {
	integer := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)}
	srv, received := recordingServer(t, answers(`{"name": "hay", "id": 9}`, 201))
	p, c := feedingPlan(integer, integer)
	// The first producer points at the name, a string, so it does not fit.
	feeding := p.Operations["POST /animals/{id}/feedings"]
	feeding.Requires[1].Producers = []plan.Producer{
		{Op: "POST /feeds", From: "response.body.name", Match: plan.MatchID},
		{Op: "POST /feeds", From: "response.body.id", Match: plan.MatchID},
	}

	runOne(t, srv, Config{}, p, c)

	hits := received()
	if len(hits) != 3 {
		t.Fatalf("server received %q, want 3 requests", lines(hits))
	}
	got := bodies(t, hits[2:])
	want := []map[string]any{{"feedId": 9.0, "quantity": 1.0}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %v, want %v", got, want)
	}
}

// A plan that asks for a body property the contract does not have is stale.
// The operation is skipped and the run goes on: it is not sent, and the run
// does not end with an error.
func TestRunSkipsUnknownBodyProperty(t *testing.T) {
	integer := &contract.Schema{Type: contract.SchemaTypeInteger, Min: ptr(1.0)}
	srv, received := recordingServer(t, answers(`{"id": 9}`, 201))
	p, c := feedingPlan(integer, integer)
	feeding := p.Operations["POST /animals/{id}/feedings"]
	feeding.Requires = append(feeding.Requires, plan.Requirement{
		Param:     "ghost",
		In:        plan.Body,
		Producers: []plan.Producer{{Op: "POST /feeds", From: "response.body.id", Match: plan.MatchID}},
	})
	p.Operations["POST /animals/{id}/feedings"] = feeding

	runOne(t, srv, Config{}, p, c)

	want := []string{"POST /animals", "POST /feeds"}
	if got := lines(received()); !reflect.DeepEqual(got, want) {
		t.Errorf("server received %q, want %q", got, want)
	}
}

// The base of the feedings has feedId 9, and the variants change one property
// of that base. A variant that sets feedId to 0 is a new request even though
// the minimal value of feedId is 0: what counts is the base that was sent, not
// the one the schema alone would give.
func TestRunBoundariesOfAPoolProperty(t *testing.T) {
	srv, received := recordingServer(t, answers(`{"id": 9}`, 201))
	p, c := feedingPlan(zeroToOne(), zeroToOne())

	runOne(t, srv, Config{Boundaries: true}, p, c)

	hits := received()
	if len(hits) < 3 {
		t.Fatalf("server received %d requests, want at least 3", len(hits))
	}
	got := bodies(t, hits[2:])
	want := []map[string]any{
		{"feedId": 9.0, "quantity": 0.0}, // the base
		{"feedId": 0.0, "quantity": 0.0},
		{"feedId": 1.0, "quantity": 0.0},
		{"feedId": 9.0, "quantity": 1.0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("bodies = %v, want %v", got, want)
	}
}

// A body that is not an object is sent as it is: only an object has properties
// to fill from the Pool, and an operation that asks for none must not lose its
// body. The minimal value of an array is [].
func TestRunSendsArrayBody(t *testing.T) {
	srv, received := recordingServer(t, nil)
	p, c := onePost(&contract.Schema{
		Type:  contract.SchemaTypeArray,
		Items: object([]string{"name"}, map[string]*contract.Schema{"name": oneChar()}),
	})

	runOne(t, srv, Config{}, p, c)

	hits := received()
	if len(hits) != 1 {
		t.Fatalf("server received %d requests, want 1", len(hits))
	}
	if got := string(hits[0].Body); got != "[]" {
		t.Errorf("body = %s, want []", got)
	}
}

// A scalar body is sent as it is too: the minimal value of a string is "", and
// it must not become the [] of an array.
func TestRunSendsScalarBody(t *testing.T) {
	srv, received := recordingServer(t, nil)
	p, c := onePost(&contract.Schema{Type: contract.SchemaTypeString})

	runOne(t, srv, Config{}, p, c)

	hits := received()
	if len(hits) != 1 {
		t.Fatalf("server received %d requests, want 1", len(hits))
	}
	if got := string(hits[0].Body); got != `""` {
		t.Errorf(`body = %s, want ""`, got)
	}
}
