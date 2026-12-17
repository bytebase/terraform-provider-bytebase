package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty/msgpack"
	"github.com/hashicorp/terraform-plugin-go/tfprotov5"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"google.golang.org/protobuf/proto"

	v1pb "buf.build/gen/go/bytebase/bytebase/protocolbuffers/go/v1"
)

func TestConvertToV1TableCatalog_ObjectSchemaJSON(t *testing.T) {
	raw := map[string]any{
		"name":               "users_index",
		"columns":            schema.NewSet(columnHash, nil),
		"object_schema_json": `{"type":"OBJECT","structKind":{"properties":{"email":{"type":"STRING","semanticType":"abc"}}}}`,
	}
	got, err := convertToV1TableCatalog(raw)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if got.GetObjectSchema() == nil {
		t.Fatal("expected ObjectSchema variant, got nil")
	}
	if got.GetObjectSchema().GetType() != v1pb.ObjectSchema_OBJECT {
		t.Errorf("wrong type: %v", got.GetObjectSchema().GetType())
	}
	if got.GetColumns() != nil {
		t.Errorf("expected Columns variant unset, got %+v", got.GetColumns())
	}
}

func TestConvertToV1TableCatalog_ColumnsOnly_StillWorks(t *testing.T) {
	col := map[string]any{
		"name":           "id",
		"semantic_type":  "",
		"classification": "",
	}
	raw := map[string]any{
		"name":               "users",
		"columns":            schema.NewSet(columnHash, []any{col}),
		"object_schema_json": "",
	}
	got, err := convertToV1TableCatalog(raw)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if got.GetColumns() == nil {
		t.Fatal("expected Columns variant")
	}
	if len(got.GetColumns().Columns) != 1 {
		t.Errorf("expected 1 column, got %d", len(got.GetColumns().Columns))
	}
	if got.GetObjectSchema() != nil {
		t.Errorf("expected ObjectSchema variant unset, got %+v", got.GetObjectSchema())
	}
}

func TestConvertToV1TableCatalog_BothSet_IsError(t *testing.T) {
	col := map[string]any{
		"name": "id", "semantic_type": "", "classification": "",
	}
	raw := map[string]any{
		"name":               "mixed",
		"columns":            schema.NewSet(columnHash, []any{col}),
		"object_schema_json": `{"type":"OBJECT"}`,
	}
	_, err := convertToV1TableCatalog(raw)
	if err == nil {
		t.Fatal("expected error for mutually-exclusive columns + object_schema_json")
	}
}

func TestConvertToV1TableCatalog_NeitherSet_EmitsEmptyColumns(t *testing.T) {
	// After Task 5 relaxed columns to Optional, an HCL table with only
	// a name is valid. The convert function should still produce a
	// valid TableCatalog — pick the Columns variant with zero columns.
	raw := map[string]any{
		"name":               "empty",
		"columns":            schema.NewSet(columnHash, nil),
		"object_schema_json": "",
	}
	got, err := convertToV1TableCatalog(raw)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	if got.GetColumns() == nil {
		t.Fatal("expected Columns variant (possibly empty)")
	}
	if len(got.GetColumns().Columns) != 0 {
		t.Errorf("expected zero columns, got %d", len(got.GetColumns().Columns))
	}
}

func TestFlattenDatabaseCatalog_ObjectSchema(t *testing.T) {
	catalog := &v1pb.DatabaseCatalog{
		Name: "instances/x/databases/y/catalog",
		Schemas: []*v1pb.SchemaCatalog{{
			Name: "",
			Tables: []*v1pb.TableCatalog{{
				Name: "users_index",
				Kind: &v1pb.TableCatalog_ObjectSchema{
					ObjectSchema: &v1pb.ObjectSchema{
						Type: v1pb.ObjectSchema_OBJECT,
						Kind: &v1pb.ObjectSchema_StructKind_{
							StructKind: &v1pb.ObjectSchema_StructKind{
								Properties: map[string]*v1pb.ObjectSchema{
									"email": {Type: v1pb.ObjectSchema_STRING, SemanticType: "abc"},
								},
							},
						},
					},
				},
			}},
		}},
	}
	out := flattenDatabaseCatalog(catalog)
	if len(out) != 1 {
		t.Fatalf("expected 1 catalog, got %d", len(out))
	}
	schemas := out[0].(map[string]any)["schemas"].(*schema.Set).List()
	if len(schemas) == 0 {
		t.Fatal("no schemas in flattened catalog")
	}
	tables := schemas[0].(map[string]any)["tables"].(*schema.Set).List()
	if len(tables) == 0 {
		t.Fatal("no tables in flattened catalog")
	}
	rawTable := tables[0].(map[string]any)
	got, _ := rawTable["object_schema_json"].(string)
	if got == "" {
		t.Fatal("object_schema_json not populated in flattened state")
	}
	// Ensure the canonical form contains the expected semantic type.
	if !strings.Contains(got, `"abc"`) {
		t.Errorf("canonical JSON missing semantic type abc: %s", got)
	}
}

func TestFlattenDatabaseCatalog_ColumnsPathUnchanged(t *testing.T) {
	catalog := &v1pb.DatabaseCatalog{
		Name: "instances/x/databases/y/catalog",
		Schemas: []*v1pb.SchemaCatalog{{
			Name: "",
			Tables: []*v1pb.TableCatalog{{
				Name: "users",
				Kind: &v1pb.TableCatalog_Columns_{
					Columns: &v1pb.TableCatalog_Columns{
						Columns: []*v1pb.ColumnCatalog{{
							Name:           "email",
							Classification: "1-1",
							SemanticType:   "email-mask",
						}},
					},
				},
			}},
		}},
	}
	out := flattenDatabaseCatalog(catalog)
	schemas := out[0].(map[string]any)["schemas"].(*schema.Set).List()
	tables := schemas[0].(map[string]any)["tables"].(*schema.Set).List()
	rawTable := tables[0].(map[string]any)

	// object_schema_json should be empty for a Columns-variant table.
	if got, _ := rawTable["object_schema_json"].(string); got != "" {
		t.Errorf("expected empty object_schema_json for columns table, got %q", got)
	}
	// Columns must still be populated.
	cols := rawTable["columns"].(*schema.Set).List()
	if len(cols) != 1 {
		t.Fatalf("expected 1 column, got %d", len(cols))
	}
	if _, ok := rawTable["classification"]; ok {
		t.Fatal("table classification was removed in Bytebase 3.26")
	}
	if _, ok := cols[0].(map[string]any)["labels"]; ok {
		t.Fatal("column labels were removed in Bytebase 3.26")
	}
	for _, r := range []*schema.Resource{resourceDatabase(), dataSourceDatabase()} {
		d := schema.TestResourceDataRaw(t, r.Schema, nil)
		if err := d.Set("catalog", out); err != nil {
			t.Fatal(err)
		}
		got, err := convertToV1DatabaseCatalog(d, "instances/x/databases/y")
		if err != nil || !proto.Equal(got, catalog) {
			t.Fatalf("catalog lost column metadata: %v, %v", got, err)
		}
	}
}

func TestDatabaseCatalogSchema(t *testing.T) {
	for _, r := range []*schema.Resource{resourceDatabase(), dataSourceDatabase()} {
		catalog := r.Schema["catalog"].Elem.(*schema.Resource).Schema
		schemas := catalog["schemas"].Elem.(*schema.Resource).Schema
		tables := schemas["tables"].Elem.(*schema.Resource).Schema
		columns := tables["columns"].Elem.(*schema.Resource).Schema
		if tables["classification"] != nil || columns["labels"] != nil {
			t.Error("removed catalog fields are still exposed")
		}
		if columns["classification"] == nil || columns["semantic_type"] == nil || r.Schema["labels"] == nil {
			t.Error("supported column attributes and database labels must remain available")
		}
	}
}

func TestDatabaseCatalogUpgradeFrom325(t *testing.T) {
	// The SDK removes attributes absent from the new schema, including in nested sets.
	p := NewProvider()
	resp, err := p.GRPCProvider().UpgradeResourceState(t.Context(), &tfprotov5.UpgradeResourceStateRequest{
		TypeName: "bytebase_database",
		RawState: &tfprotov5.RawState{JSON: []byte(`{
			"name":"instances/test/databases/app", "project":"projects/test",
			"labels":{"env":"test"},
			"catalog":[{"schemas":[{"name":"public","tables":[{
				"name":"users","classification":"old",
				"columns":[{"name":"email","labels":{"old":"label"},"classification":"1-1","semantic_type":"email"}]
			}]}]}]
		}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.UpgradedState == nil || len(resp.Diagnostics) != 0 {
		t.Fatalf("state upgrade failed: %v", resp.Diagnostics)
	}
	state, err := msgpack.Unmarshal(resp.UpgradedState.MsgPack, schemaMapType(p.ResourcesMap["bytebase_database"].Schema))
	if err != nil {
		t.Fatal(err)
	}
	table := state.GetAttr("catalog").AsValueSlice()[0].GetAttr("schemas").AsValueSlice()[0].GetAttr("tables").AsValueSlice()[0]
	column := table.GetAttr("columns").AsValueSlice()[0]
	if table.Type().HasAttribute("classification") || column.Type().HasAttribute("labels") {
		t.Fatal("state retained removed catalog attributes")
	}
	if column.GetAttr("classification").AsString() != "1-1" || column.GetAttr("semantic_type").AsString() != "email" ||
		state.GetAttr("labels").AsValueMap()["env"].AsString() != "test" {
		t.Fatal("upgrade changed supported attributes")
	}
}

func TestFlattenDatabaseCatalog_EmptyCatalog(t *testing.T) {
	catalog := &v1pb.DatabaseCatalog{
		Name: "instances/x/databases/y/catalog",
	}

	out := flattenDatabaseCatalog(catalog)
	if len(out) != 0 {
		t.Fatalf("expected empty catalog to flatten to no Terraform catalog block, got %d", len(out))
	}
}
