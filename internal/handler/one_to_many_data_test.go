package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ninofelino12/sqlbuilder/internal/db"
)

func TestFindOneToManyDataRelation(t *testing.T) {
	metadata := &db.Metadata{
		Schema: "public",
		Tables: []db.Table{{
			Name:   "appointments",
			Schema: "public",
			Columns: []db.Column{
				{Name: "id", PrimaryKey: true},
				{Name: "property_id"},
				{Name: "client_id"},
			},
		}},
		Relations: db.Relations{OneToMany: []db.Relation{
			{
				Kind: "one_to_many", FromSchema: "public", FromTable: "properties", FromColumns: []string{"id"},
				ToSchema: "public", ToTable: "appointments", ToColumns: []string{"property_id"},
			},
			{
				Kind: "one_to_many", FromSchema: "public", FromTable: "users", FromColumns: []string{"id"},
				ToSchema: "public", ToTable: "appointments", ToColumns: []string{"client_id"},
			},
		}},
	}

	t.Run("matches exact parent child and foreign key", func(t *testing.T) {
		relation, child, err := findOneToManyDataRelation(metadata, "public", "properties", "public", "appointments", "property_id")
		if err != nil {
			t.Fatalf("valid relation rejected: %v", err)
		}
		if relation.ToColumns[0] != "property_id" || child.Name != "appointments" {
			t.Fatalf("unexpected match: relation=%+v child=%+v", relation, child)
		}
	})

	t.Run("rejects incorrect foreign key", func(t *testing.T) {
		if _, _, err := findOneToManyDataRelation(metadata, "public", "properties", "public", "appointments", "client_id"); err == nil {
			t.Fatal("incorrect relationship was accepted")
		}
	})

	t.Run("rejects unrelated table", func(t *testing.T) {
		if _, _, err := findOneToManyDataRelation(metadata, "public", "users", "public", "properties", "id"); err == nil {
			t.Fatal("unrelated tables were accepted")
		}
	})
}

func TestParseOneToManyInt(t *testing.T) {
	for _, test := range []struct {
		name                       string
		raw                        string
		fallback, minimum, maximum int
		want                       int
		wantErr                    bool
	}{
		{name: "default", raw: "", fallback: 100, minimum: 1, maximum: 500, want: 100},
		{name: "valid", raw: "42", fallback: 100, minimum: 1, maximum: 500, want: 42},
		{name: "below range", raw: "0", fallback: 100, minimum: 1, maximum: 500, wantErr: true},
		{name: "above range", raw: "501", fallback: 100, minimum: 1, maximum: 500, wantErr: true},
		{name: "not a number", raw: "many", fallback: 100, minimum: 1, maximum: 500, wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseOneToManyInt(test.raw, test.fallback, test.minimum, test.maximum)
			if test.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got value %d", got)
				}
				return
			}
			if err != nil || got != test.want {
				t.Fatalf("got (%d, %v), want (%d, nil)", got, err, test.want)
			}
		})
	}
}

func TestOneToManyDataRejectsWriteMethods(t *testing.T) {
	service := New("")
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/one-to-many/data", nil)

	service.OneToManyData(recorder, request)

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got status %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}
