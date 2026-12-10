package handler

import (
	"testing"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

func TestValidateQueryMetadata(t *testing.T) {
	metadata := &db.Metadata{Tables: []db.Table{{
		Name:   "orders",
		Schema: "sales",
		Columns: []db.Column{
			{Name: "id"},
			{Name: "customer_id"},
		},
		ForeignKeys: []db.ForeignKey{{
			ForeignKeySchema: "sales",
			ForeignKeyTable:  "orders",
			ForeignKeyColumn: "customer_id",
			PrimaryKeySchema: "sales",
			PrimaryKeyTable:  "customers",
			PrimaryKeyColumn: "id",
		}},
	}}}
	fk := metadata.Tables[0].ForeignKeys[0]

	valid := queryRequest{TableName: "orders", Filters: []filterRequest{{Column: "id"}}, Relations: []relationRequest{{ForeignKey: fk}}}
	if err := validateQueryMetadata(valid, metadata); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	for name, req := range map[string]queryRequest{
		"unknown table":  {TableName: "private_data"},
		"unknown column": {TableName: "orders", Filters: []filterRequest{{Column: "password_hash"}}},
		"forged foreign key": {TableName: "orders", Relations: []relationRequest{{ForeignKey: db.ForeignKey{
			ForeignKeySchema: "sales", ForeignKeyTable: "orders", ForeignKeyColumn: "id",
			PrimaryKeySchema: "sales", PrimaryKeyTable: "customers", PrimaryKeyColumn: "id",
		}}}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateQueryMetadata(req, metadata); err == nil {
				t.Fatalf("invalid request accepted: %+v", req)
			}
		})
	}
}
