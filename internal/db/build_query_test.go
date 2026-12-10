package db

import (
	"reflect"
	"strings"
	"testing"
)

func TestBuildReadQueryUsesBindParameters(t *testing.T) {
	result := BuildReadQuery(ReadQueryRequest{
		Schema: "sales",
		Table:  "orders",
		Filters: []FilterRequest{
			{Column: "status", Op: "=", Value: "open' OR TRUE --"},
			{Column: "id", Op: "IN", Value: []interface{}{7, 8}},
		},
		Limit:  25,
		Offset: 50,
	})

	if strings.Contains(result.Query, "open' OR TRUE") {
		t.Fatalf("filter value leaked into SQL: %s", result.Query)
	}
	for _, want := range []string{`FROM "sales"."orders" AS "t"`, `"t"."status" = $1`, `"t"."id" IN ($2, $3)`, "LIMIT $4 OFFSET $5"} {
		if !strings.Contains(result.Query, want) {
			t.Errorf("query %q does not contain %q", result.Query, want)
		}
	}
	if want := []interface{}{"open' OR TRUE --", 7, 8, 25, 50}; !reflect.DeepEqual(result.Args, want) {
		t.Fatalf("args = %#v, want %#v", result.Args, want)
	}
	if want := []interface{}{"open' OR TRUE --", 7, 8}; !reflect.DeepEqual(result.TotalArgs, want) {
		t.Fatalf("total args = %#v, want %#v", result.TotalArgs, want)
	}
}

func TestBuildReadQueryQuotesIdentifiersAndAliases(t *testing.T) {
	result := BuildReadQuery(ReadQueryRequest{
		Schema: "odd-schema",
		Table:  "order-items",
		Relations: []RelationRequest{{
			FK: ForeignKey{
				ForeignKeyTable:  "line-items",
				ForeignKeyColumn: "product-id",
				PrimaryKeySchema: "catalog",
				PrimaryKeyTable:  "products",
				PrimaryKeyColumn: "id",
			},
			As: "p",
		}},
	})
	for _, want := range []string{`"odd-schema"."order-items"`, `LEFT JOIN "catalog"."products" AS "p"`, `"p"."id" = "t"."product-id"`} {
		if !strings.Contains(result.Query, want) {
			t.Errorf("query %q does not contain %q", result.Query, want)
		}
	}
}

func TestBuildReadQueryRejectsInvalidTableAndClampsNoPagination(t *testing.T) {
	if got := BuildReadQuery(ReadQueryRequest{Schema: "public", Table: "users; DROP TABLE users"}); got.Query != "" {
		t.Fatalf("invalid table produced query: %s", got.Query)
	}
	result := BuildReadQuery(ReadQueryRequest{Table: "users", Limit: -1, Offset: -1})
	if strings.Contains(result.Query, "LIMIT") || strings.Contains(result.Query, "OFFSET") {
		t.Fatalf("unexpected pagination in query: %s", result.Query)
	}
}
