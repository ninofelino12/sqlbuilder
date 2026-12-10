package db

import "testing"

func TestBuildRelationsClassifiesCardinality(t *testing.T) {
	fks := []fkConstraint{
		{
			Name: "orders_customer_fk", ChildTable: "orders", ChildColumns: []string{"customer_id"},
			ParentSchema: "public", ParentTable: "customers", ParentColumns: []string{"id"},
		},
		{
			Name: "profiles_user_fk", ChildTable: "profiles", ChildColumns: []string{"user_id"},
			ParentSchema: "public", ParentTable: "users", ParentColumns: []string{"id"},
		},
		{
			Name: "membership_user_fk", ChildTable: "memberships", ChildColumns: []string{"user_id"},
			ParentSchema: "public", ParentTable: "users", ParentColumns: []string{"id"},
		},
		{
			Name: "membership_team_fk", ChildTable: "memberships", ChildColumns: []string{"team_id"},
			ParentSchema: "public", ParentTable: "teams", ParentColumns: []string{"id"},
		},
	}
	uniques := map[string]map[string]bool{
		"profiles":    {columnsKey([]string{"user_id"}): true},
		"memberships": {columnsKey([]string{"user_id", "team_id"}): true},
	}

	got := buildRelations("public", fks, uniques)
	if len(got.ManyToOne) != 1 || got.ManyToOne[0].FromTable != "orders" {
		t.Fatalf("many-to-one = %#v, want only orders -> customers", got.ManyToOne)
	}
	if len(got.OneToMany) != 1 || got.OneToMany[0].FromTable != "customers" {
		t.Fatalf("one-to-many = %#v, want only customers -> orders", got.OneToMany)
	}
	if len(got.OneToOne) != 2 {
		t.Fatalf("one-to-one count = %d, want both directions", len(got.OneToOne))
	}
	if len(got.ManyToMany) != 1 {
		t.Fatalf("many-to-many count = %d, want 1", len(got.ManyToMany))
	}
	if got.ManyToMany[0].JoinTable != "memberships" {
		t.Fatalf("join table = %q, want memberships", got.ManyToMany[0].JoinTable)
	}
}

func TestBuildRelationsDoesNotInferManyToManyWithoutUniquePair(t *testing.T) {
	fks := []fkConstraint{
		{Name: "x_a", ChildTable: "link", ChildColumns: []string{"a_id"}, ParentSchema: "public", ParentTable: "a", ParentColumns: []string{"id"}},
		{Name: "x_b", ChildTable: "link", ChildColumns: []string{"b_id"}, ParentSchema: "public", ParentTable: "b", ParentColumns: []string{"id"}},
	}
	got := buildRelations("public", fks, map[string]map[string]bool{})
	if len(got.ManyToMany) != 0 {
		t.Fatalf("many-to-many = %#v, want none without unique pair", got.ManyToMany)
	}
}
