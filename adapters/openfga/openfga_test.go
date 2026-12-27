package openfga_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/openfga/openfga/pkg/server"
	"github.com/openfga/openfga/pkg/storage/memory"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/adapters/openfga"
)

//go:embed testdata/model.fga
var model string

var (
	cat    = mayi.NewCatalogue()
	seats  = cat.Limit("seats")
	invite = cat.Action("members.invite", "studio", mayi.Write, mayi.Consumes(seats))
	update = cat.Action("project.update", "project", mayi.Write)

	relations = map[mayi.Action]string{invite: "can_invite", update: "can_update"}
)

// fga is an OpenFGA server in this process, with a store and the model above.
type fga struct {
	*server.Server
	store, model string
	batches      []int
}

func (f *fga) BatchCheck(ctx context.Context, req *openfgav1.BatchCheckRequest) (*openfgav1.BatchCheckResponse, error) {
	f.batches = append(f.batches, len(req.GetChecks()))
	return f.Server.BatchCheck(ctx, req)
}

func start(t *testing.T, facts ...string) *fga {
	t.Helper()
	srv, err := server.NewServerWithOpts(server.WithDatastore(memory.New()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	store, err := srv.CreateStore(t.Context(), &openfgav1.CreateStoreRequest{Name: t.Name()[:min(len(t.Name()), 64)]})
	if err != nil {
		t.Fatal(err)
	}
	m := transformer.MustTransformDSLToProto(model)
	written, err := srv.WriteAuthorizationModel(t.Context(), &openfgav1.WriteAuthorizationModelRequest{
		StoreId:         store.GetId(),
		SchemaVersion:   m.GetSchemaVersion(),
		TypeDefinitions: m.GetTypeDefinitions(),
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &fga{Server: srv, store: store.GetId(), model: written.GetAuthorizationModelId()}
	for batch := range slices.Chunk(facts, 100) {
		writes := &openfgav1.WriteRequestWrites{}
		for _, fact := range batch {
			object, rest, _ := strings.Cut(fact, "#")
			relation, user, _ := strings.Cut(rest, "@")
			writes.TupleKeys = append(writes.TupleKeys, &openfgav1.TupleKey{Object: object, Relation: relation, User: user})
		}
		_, err := srv.Write(t.Context(), &openfgav1.WriteRequest{StoreId: f.store, AuthorizationModelId: f.model, Writes: writes})
		if err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *fga) config() openfga.Config {
	return openfga.Config{Store: f.store, Model: f.model, Relations: relations}
}

// checker answers with srv's permissions for studios in good standing, with every seat taken.
func (f *fga) checker(t *testing.T, srv openfga.Server) *mayi.Checker {
	t.Helper()
	source, err := openfga.New(t.Context(), srv, cat, f.config())
	if err != nil {
		t.Fatal(err)
	}
	return mayi.New(cat, mayi.Sources{
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			return slices.Repeat([]mayi.Tenant{"st_1"}, len(resources)), nil
		},
		Permissions: source.Permissions,
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) {
			return mayi.Standing{Stage: "active"}, nil
		},
		Usage: func(context.Context, mayi.Tenant, []mayi.Limit) (map[mayi.Limit]mayi.Usage, error) {
			return map[mayi.Limit]mayi.Usage{seats: mayi.Used(5).Of(5)}, nil
		},
	})
}

func user(id string) mayi.Subject     { return mayi.Subject{Type: "user", ID: id} }
func studio(id string) mayi.Resource  { return mayi.Resource{Type: "studio", ID: id} }
func project(id string) mayi.Resource { return mayi.Resource{Type: "project", ID: id} }

func updates(who mayi.Subject, projects ...string) []mayi.Query {
	queries := make([]mayi.Query, len(projects))
	for i, id := range projects {
		queries[i] = mayi.Query{Subject: who, Action: update, Resource: project(id)}
	}
	return queries
}

func words(decisions []mayi.Decision) []string {
	out := make([]string, len(decisions))
	for i, d := range decisions {
		out[i] = d.String()
	}
	return out
}

func TestAHierarchyDecidesWhoIsPermitted(t *testing.T) {
	f := start(t,
		"studio:st_1#owner@user:olive",
		"studio:st_1#admin@user:adam",
		"studio:st_2#owner@user:sam",
		"workspace:w_1#studio@studio:st_1",
		"workspace:w_1#editor@user:eve",
		"workspace:w_2#studio@studio:st_1",
		"folder:f_1#workspace@workspace:w_1",
		"folder:f_2#parent@folder:f_1",
		"folder:f_3#parent@folder:f_2",
		"project:top#workspace@workspace:w_1",
		"project:deep#folder@folder:f_3",
		"project:other#workspace@workspace:w_2",
	)
	tests := []struct {
		who  string
		do   mayi.Action
		on   mayi.Resource
		want string
	}{
		{"eve", update, project("top"), "allowed"},
		{"eve", update, project("deep"), "allowed"},
		{"eve", update, project("other"), "refused: permission"},
		{"adam", update, project("other"), "allowed"},
		{"olive", update, project("deep"), "allowed"},
		{"sam", update, project("deep"), "refused: permission"},
		{"noor", update, project("top"), "refused: permission"},
		{"eve", update, project("nowhere"), "refused: permission"},
		// Only someone who may invite is told that the seats are taken.
		{"adam", invite, studio("st_1"), "refused: quota (seats, 5 of 5)"},
		{"olive", invite, studio("st_1"), "refused: quota (seats, 5 of 5)"},
		{"eve", invite, studio("st_1"), "refused: permission"},
		{"sam", invite, studio("st_1"), "refused: permission"},
	}
	queries := make([]mayi.Query, len(tests))
	for i, tt := range tests {
		queries[i] = mayi.Query{Subject: user(tt.who), Action: tt.do, Resource: tt.on}
	}
	decisions, err := f.checker(t, f).CheckAll(t.Context(), queries)
	if err != nil {
		t.Fatal(err)
	}
	for i, tt := range tests {
		if got := decisions[i].String(); got != tt.want {
			t.Errorf("%s, %s on %s: %s, want %s", tt.who, tt.do.Name(), tt.on.ID, got, tt.want)
		}
	}
	if !slices.Equal(f.batches, []int{len(tests)}) {
		t.Errorf("batches of %v, want one of %d", f.batches, len(tests))
	}
}

func TestOneHundredAndTwentyChecksAreThreeBatches(t *testing.T) {
	facts := []string{"workspace:w_1#editor@user:eve"}
	var ids, want []string
	for i := range 120 {
		id := fmt.Sprintf("p_%d", i)
		ids = append(ids, id)
		if i%7 == 0 {
			facts = append(facts, "project:"+id+"#workspace@workspace:w_1")
			want = append(want, "allowed")
		} else {
			want = append(want, "refused: permission")
		}
	}
	f := start(t, facts...)
	decisions, err := f.checker(t, f).CheckAll(t.Context(), updates(user("eve"), ids...))
	if err != nil {
		t.Fatal(err)
	}
	if got := words(decisions); !slices.Equal(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if !slices.Equal(f.batches, []int{50, 50, 20}) {
		t.Errorf("batches of %v, want 50, 50 and 20", f.batches)
	}
}

// OpenFGA refuses a whole batch for an id it cannot hold.
func TestAnIDOpenFGACannotHoldTakesNoOtherAnswerAway(t *testing.T) {
	f := start(t, "workspace:w_1#editor@user:eve", "project:ok#workspace@workspace:w_1")
	checker := f.checker(t, f)
	for _, id := range []string{"a b", "a\tb", strings.Repeat("x", 300), "a:b", "a#b", "*", "a\x00b"} {
		decisions, err := checker.CheckAll(t.Context(), updates(user("eve"), "ok", id, "nowhere"))
		if got, want := words(decisions), []string{"allowed", "no answer", "refused: permission"}; !slices.Equal(got, want) {
			t.Errorf("%.20q: got %v, want %v", id, got, want)
		}
		if !errors.Is(err, mayi.ErrMissingInput) {
			t.Errorf("%.20q: error %v, want one saying the permission is not known", id, err)
		}
	}
}

// OpenFGA would answer for everyone, and for everyone in a group.
func TestAPersonIsNeverReadAsEveryoneOrAsAGroup(t *testing.T) {
	f := start(t,
		"workspace:open#editor@user:*",
		"workspace:open#editor@workspace:w_1#editor",
		"project:p#workspace@workspace:open",
	)
	checker := f.checker(t, f)
	for _, who := range []mayi.Subject{
		user("*"),
		{Type: "workspace", ID: "w_1#editor"},
		{Type: "workspace:w_1#editor", ID: "x"},
	} {
		decisions, err := checker.CheckAll(t.Context(), updates(who, "p"))
		if got := decisions[0].String(); got != "no answer" || err == nil {
			t.Errorf("%v: %s and error %v, want no answer and why", who, got, err)
		}
	}
	decisions, err := checker.CheckAll(t.Context(), updates(user("anyone"), "p"))
	if got := decisions[0].String(); got != "allowed" || err != nil {
		t.Errorf("a person, on what everyone may edit: %s and error %v, want allowed", got, err)
	}
}

// 25 is where OpenFGA stops following a hierarchy by default.
func TestAHierarchyTooDeepToFollowIsNoAnswer(t *testing.T) {
	facts := []string{"workspace:w_1#editor@user:eve", "folder:f_0#workspace@workspace:w_1"}
	for i := 1; i <= 30; i++ {
		facts = append(facts, fmt.Sprintf("folder:f_%d#parent@folder:f_%d", i, i-1))
	}
	facts = append(facts, "project:near#folder@folder:f_10", "project:far#folder@folder:f_30", "project:far2#folder@folder:f_30")
	f := start(t, facts...)
	decisions, err := f.checker(t, f).CheckAll(t.Context(), updates(user("eve"), "near", "far", "far2"))
	if got, want := words(decisions), []string{"allowed", "no answer", "no answer"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if err == nil || !strings.Contains(err.Error(), "resolution depth exceeded") {
		t.Errorf("error %v, want the depth", err)
	}
}

// answering stands in for a server whose batches go wrong.
type answering struct {
	openfga.Server
	batchCheck func(n int, req *openfgav1.BatchCheckRequest) (*openfgav1.BatchCheckResponse, error)
	n          int
}

func (a *answering) BatchCheck(ctx context.Context, req *openfgav1.BatchCheckRequest) (*openfgav1.BatchCheckResponse, error) {
	a.n++
	if a.batchCheck != nil {
		if res, err := a.batchCheck(a.n, req); res != nil || err != nil {
			return res, err
		}
	}
	return a.Server.BatchCheck(ctx, req)
}

func located(queries []mayi.Query) []mayi.Located {
	out := make([]mayi.Located, len(queries))
	for i, q := range queries {
		out[i] = mayi.Located{Query: q, Tenant: "st_1"}
	}
	return out
}

func TestABatchThatFailsLeavesTheOthersAnswered(t *testing.T) {
	f := start(t)
	down := errors.New("the datastore is down")
	srv := &answering{Server: f, batchCheck: func(n int, _ *openfgav1.BatchCheckRequest) (*openfgav1.BatchCheckResponse, error) {
		if n == 2 {
			return nil, down
		}
		return nil, nil
	}}
	source, err := openfga.New(t.Context(), srv, cat, f.config())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 120)
	for i := range ids {
		ids[i] = fmt.Sprintf("p_%d", i)
	}
	answers, err := source.Permissions(t.Context(), located(updates(user("eve"), ids...)))
	if !errors.Is(err, down) {
		t.Errorf("error %v, want %v", err, down)
	}
	want := slices.Concat(
		slices.Repeat([]mayi.Permission{mayi.NotPermitted}, 50),
		make([]mayi.Permission, 50),
		slices.Repeat([]mayi.Permission{mayi.NotPermitted}, 20),
	)
	if !slices.Equal(answers, want) {
		t.Errorf("got %v\nwant %v", answers, want)
	}
}

func TestACheckMissingFromTheAnswerIsNotARefusal(t *testing.T) {
	f := start(t)
	srv := &answering{Server: f, batchCheck: func(int, *openfgav1.BatchCheckRequest) (*openfgav1.BatchCheckResponse, error) {
		return &openfgav1.BatchCheckResponse{}, nil
	}}
	source, err := openfga.New(t.Context(), srv, cat, f.config())
	if err != nil {
		t.Fatal(err)
	}
	answers, err := source.Permissions(t.Context(), located(updates(user("eve"), "p")))
	if !slices.Equal(answers, []mayi.Permission{0}) || err == nil {
		t.Errorf("answers %v and error %v, want a permission that is not known, and why", answers, err)
	}
}

func TestAReasonThatChecksShareIsGivenOnce(t *testing.T) {
	f := start(t)
	source, err := openfga.New(t.Context(), f, cat, f.config())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	answers, err := source.Permissions(ctx, located(updates(user("eve"), "p_1", "p_2", "p_3", "p_4")))
	if !slices.Equal(answers, make([]mayi.Permission, 4)) {
		t.Errorf("answers %v, want none known", answers)
	}
	if err == nil || strings.Count(err.Error(), "context canceled") != 1 {
		t.Errorf("error %v, want the reason once", err)
	}
}

func TestNewFailsOnARelationTheModelDoesNotHave(t *testing.T) {
	f := start(t)
	tests := []struct {
		name string
		cfg  openfga.Config
		want []string
	}{
		{
			"no relation given",
			openfga.Config{Store: f.store, Model: f.model, Relations: map[mayi.Action]string{update: "can_update"}},
			[]string{`action "members.invite" is given no relation`},
		},
		{
			"misspelt, and defined on another type",
			openfga.Config{Store: f.store, Model: f.model, Relations: map[mayi.Action]string{invite: "can_invit", update: "can_invite"}},
			[]string{
				`action "members.invite" is given relation "can_invit", which the model does not define on "studio"`,
				`action "project.update" is given relation "can_invite", which the model does not define on "project"`,
			},
		},
		{
			"no such model",
			openfga.Config{Store: f.store, Model: f.store, Relations: relations},
			[]string{"reading model"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source, err := openfga.New(t.Context(), f, cat, tt.cfg)
			if source != nil || err == nil {
				t.Fatalf("source %v and error %v, want only an error", source, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not say %q", err, want)
				}
			}
		})
	}
}
