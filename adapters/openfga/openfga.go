// Package openfga answers mayi's Permissions source from an [OpenFGA] model, for an app
// whose permissions follow a hierarchy: whoever edits a workspace edits the folders in it,
// the folders in those, and their projects.
//
// OpenFGA decides who is permitted. mayi asks it once for all the checks of a request, and
// goes on to the tenant's standing, plan and quotas for those it permits.
//
// # Running OpenFGA in the app's process
//
// The example does so, with OpenFGA's data in memory. An app keeps it in a database, such
// as Postgres, in a schema of its own: OpenFGA migrates its tables with goose, and in a
// schema that the app migrates with goose too, both count in one version table and
// OpenFGA's migrations can be skipped with no error. Its migrations also change goose's
// global settings, so an app that uses those runs its own first or sets them again.
//
// [OpenFGA]: https://openfga.dev
package openfga

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"

	"github.com/shutthegoatup/mayi"
)

// maxChecks is the most checks OpenFGA takes in one BatchCheck, unless its server is
// configured otherwise.
const maxChecks = 50

// Server is what a [Source] uses of OpenFGA's API. The server in
// github.com/openfga/openfga/pkg/server has both methods, so OpenFGA can run inside the
// app's own process.
type Server interface {
	ReadAuthorizationModel(context.Context, *openfgav1.ReadAuthorizationModelRequest) (*openfgav1.ReadAuthorizationModelResponse, error)
	BatchCheck(context.Context, *openfgav1.BatchCheckRequest) (*openfgav1.BatchCheckResponse, error)
}

// Config says which model answers, and with which of its relations.
type Config struct {
	// Store and Model are the ids OpenFGA gave the store and the authorization model.
	Store, Model string

	// Relations gives each action in the catalogue the relation that permits it, which
	// the model defines on the action's type of resource.
	Relations map[mayi.Action]string
}

// Source answers which queries are permitted.
type Source struct {
	server       Server
	store, model string
	relations    map[mayi.Action]string
}

// New makes a Source for the catalogue's actions. It reads the model and fails if an
// action has no relation there, so that a misspelt one stops the app from starting and
// does not leave every check of its action without an answer.
func New(ctx context.Context, server Server, catalogue *mayi.Catalogue, cfg Config) (*Source, error) {
	res, err := server.ReadAuthorizationModel(ctx, &openfgav1.ReadAuthorizationModelRequest{
		StoreId: cfg.Store,
		Id:      cfg.Model,
	})
	if err != nil {
		return nil, fmt.Errorf("openfga: reading model %q of store %q: %w", cfg.Model, cfg.Store, err)
	}
	defined := map[string]map[string]*openfgav1.Userset{}
	for _, t := range res.GetAuthorizationModel().GetTypeDefinitions() {
		defined[t.GetType()] = t.GetRelations()
	}
	var errs []error
	for _, a := range catalogue.Actions() {
		relation, given := cfg.Relations[a]
		_, ok := defined[a.Resource()][relation]
		switch {
		case !given:
			errs = append(errs, fmt.Errorf("openfga: action %q is given no relation", a.Name()))
		case !ok:
			errs = append(errs, fmt.Errorf("openfga: action %q is given relation %q, which the model does not define on %q", a.Name(), relation, a.Resource()))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &Source{server: server, store: cfg.Store, model: cfg.Model, relations: maps.Clone(cfg.Relations)}, nil
}

// Permissions is the source of that name in [mayi.Sources]. A query OpenFGA has no answer
// to is left at the zero Permission, which is not known, and the error says why: it does
// not take the others' answers away. A reason that several share is given once.
func (s *Source) Permissions(ctx context.Context, queries []mayi.Located) ([]mayi.Permission, error) {
	var errs []error
	seen := map[string]bool{}
	fail := func(reason string, err error) {
		if !seen[reason] {
			seen[reason] = true
			errs = append(errs, err)
		}
	}

	tuples := make([]*openfgav1.CheckRequestTupleKey, len(queries))
	var ask []int
	for i, q := range queries {
		tuple, err := s.tuple(q)
		if err != nil {
			fail(err.Error(), err)
			continue
		}
		tuples[i] = tuple
		ask = append(ask, i)
	}

	answers := make([]mayi.Permission, len(queries))
	for batch := range slices.Chunk(ask, maxChecks) {
		checks := make([]*openfgav1.BatchCheckItem, len(batch))
		for n, i := range batch {
			checks[n] = &openfgav1.BatchCheckItem{TupleKey: tuples[i], CorrelationId: strconv.Itoa(i)}
		}
		res, err := s.server.BatchCheck(ctx, &openfgav1.BatchCheckRequest{
			StoreId:              s.store,
			AuthorizationModelId: s.model,
			Checks:               checks,
		})
		if err != nil {
			fail(err.Error(), fmt.Errorf("openfga: %w", err))
			continue
		}
		for _, i := range batch {
			reason := "the answer left it out"
			switch r := res.GetResult()[strconv.Itoa(i)].GetCheckResult().(type) {
			case *openfgav1.BatchCheckSingleResult_Allowed:
				answers[i] = mayi.NotPermitted
				if r.Allowed {
					answers[i] = mayi.Permitted
				}
				continue
			case *openfgav1.BatchCheckSingleResult_Error:
				reason = r.Error.GetMessage()
			}
			t := tuples[i]
			fail(reason, fmt.Errorf("openfga: %s#%s@%s: %s", t.GetObject(), t.GetRelation(), t.GetUser(), reason))
		}
	}
	return answers, errors.Join(errs...)
}

// tuple writes a query as OpenFGA is asked it. It fails on one that would be refused before
// any check is made, because the whole batch is refused with it.
func (s *Source) tuple(q mayi.Located) (*openfgav1.CheckRequestTupleKey, error) {
	// To OpenFGA the id "*" is everyone of the type, and one with a "#" is a group.
	if id := q.Subject.ID; id == "*" || strings.Contains(id, "#") {
		return nil, fmt.Errorf("openfga: %q is not the id of one %s", id, q.Subject.Type)
	}
	t := &openfgav1.CheckRequestTupleKey{
		User:     q.Subject.Type + ":" + q.Subject.ID,
		Relation: s.relations[q.Action],
		Object:   q.Resource.Type + ":" + q.Resource.ID,
	}
	if err := t.Validate(); err != nil {
		return nil, fmt.Errorf("openfga: %w", err)
	}
	return t, nil
}
