package openfga_test

import (
	"context"
	"fmt"
	"log"

	openfgav1 "github.com/openfga/api/proto/openfga/v1"
	"github.com/openfga/language/pkg/go/transformer"
	"github.com/openfga/openfga/pkg/server"
	"github.com/openfga/openfga/pkg/storage/memory"

	"github.com/shutthegoatup/mayi"
	"github.com/shutthegoatup/mayi/adapters/openfga"
)

// Whoever edits a workspace may update every project in its folders, however deep.
const folders = `
model
  schema 1.1

type user

type workspace
  relations
    define editor: [user]

type folder
  relations
    define workspace: [workspace]
    define parent: [folder]
    define editor: editor from workspace or editor from parent

type project
  relations
    define folder: [folder]
    define can_update: editor from folder
`

func Example() {
	ctx := context.Background()
	fga := server.MustNewServerWithOpts(server.WithDatastore(memory.New()))
	defer fga.Close()
	store, model := load(ctx, fga)

	catalogue := mayi.NewCatalogue()
	update := catalogue.Action("project.update", "project", mayi.Write)

	source, err := openfga.New(ctx, fga, catalogue, openfga.Config{
		Store:     store,
		Model:     model,
		Relations: map[mayi.Action]string{update: "can_update"},
	})
	if err != nil {
		log.Fatal(err)
	}
	may := mayi.New(catalogue, mayi.Sources{
		Permissions: source.Permissions,
		Tenants: func(_ context.Context, resources []mayi.Resource) ([]mayi.Tenant, error) {
			tenants := make([]mayi.Tenant, len(resources))
			for i := range resources {
				tenants[i] = "st_1"
			}
			return tenants, nil
		},
		Standing: func(context.Context, mayi.Tenant) (mayi.Standing, error) {
			return mayi.Standing{Stage: "active"}, nil
		},
	})

	logo := mayi.Resource{Type: "project", ID: "logo"}
	for _, who := range []string{"eve", "noor"} {
		d, err := may.Check(ctx, mayi.Query{Subject: mayi.Subject{Type: "user", ID: who}, Action: update, Resource: logo})
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(who, d)
	}
	// Output:
	// eve allowed
	// noor refused: permission
}

// load gives OpenFGA the model and who and what is where. An app writes the model when it
// changes, and keeps the ids; it writes the rest as its own data changes.
func load(ctx context.Context, fga *server.Server) (store, model string) {
	created, err := fga.CreateStore(ctx, &openfgav1.CreateStoreRequest{Name: "app"})
	if err != nil {
		log.Fatal(err)
	}
	m := transformer.MustTransformDSLToProto(folders)
	written, err := fga.WriteAuthorizationModel(ctx, &openfgav1.WriteAuthorizationModelRequest{
		StoreId:         created.GetId(),
		SchemaVersion:   m.GetSchemaVersion(),
		TypeDefinitions: m.GetTypeDefinitions(),
	})
	if err != nil {
		log.Fatal(err)
	}
	_, err = fga.Write(ctx, &openfgav1.WriteRequest{
		StoreId: created.GetId(),
		Writes: &openfgav1.WriteRequestWrites{TupleKeys: []*openfgav1.TupleKey{
			{User: "user:eve", Relation: "editor", Object: "workspace:design"},
			{User: "workspace:design", Relation: "workspace", Object: "folder:2027"},
			{User: "folder:2027", Relation: "parent", Object: "folder:spring"},
			{User: "folder:spring", Relation: "folder", Object: "project:logo"},
		}},
	})
	if err != nil {
		log.Fatal(err)
	}
	return created.GetId(), written.GetAuthorizationModelId()
}
