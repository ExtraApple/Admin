package organization_test

import (
	"context"
	"reflect"
	"testing"

	"admin/internal/organization"
	"admin/testsupport/testutil"
)

func TestRepositoryAppliesOrganizationScopeSemantics(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(organization.Models()...); err != nil {
		t.Fatalf("migrate organization models: %v", err)
	}
	repository := organization.NewGORMRepository(db)
	units := []organization.Unit{
		{Name: "First", Code: "first", Status: 1},
		{Name: "Second", Code: "second", Status: 1},
	}
	for index := range units {
		if err := repository.CreateUnit(context.Background(), &units[index]); err != nil {
			t.Fatalf("create organization %d: %v", index, err)
		}
	}

	all, total, err := repository.ListUnits(context.Background(), 0, 10, "", nil, organization.OrganizationScope{All: true})
	if err != nil || total != 2 || len(all) != 2 {
		t.Fatalf("all scope = %d, %#v, %v; want two rows", total, all, err)
	}
	empty, total, err := repository.ListUnits(context.Background(), 0, 10, "", nil, organization.OrganizationScope{})
	if err != nil || total != 0 || len(empty) != 0 {
		t.Fatalf("empty scope = %d, %#v, %v; want no rows", total, empty, err)
	}
	selected, total, err := repository.ListUnits(context.Background(), 0, 10, "", nil, organization.OrganizationScope{OrganizationIDs: []uint{units[1].ID}})
	if err != nil || total != 1 || len(selected) != 1 || selected[0].ID != units[1].ID {
		t.Fatalf("selected scope = %d, %#v, %v; want second row", total, selected, err)
	}
}

func TestScopeReaderListsAllOrganizationIDsForSystemWideAudience(t *testing.T) {
	db := testutil.OpenIsolatedSQLite(t)
	if err := db.AutoMigrate(organization.Models()...); err != nil {
		t.Fatalf("migrate organization models: %v", err)
	}
	repository := organization.NewGORMRepository(db)
	for _, unit := range []organization.Unit{{Name: "First", Code: "first", Status: 1}, {Name: "Second", Code: "second", Status: 1}} {
		if err := repository.CreateUnit(context.Background(), &unit); err != nil {
			t.Fatalf("create organization: %v", err)
		}
	}
	reader := organization.NewScopeReader(repository, organization.NewHierarchy(repository))
	ids, err := reader.AllOrganizationIDs(context.Background())
	if err != nil || len(ids) != 2 || ids[0] == 0 || ids[1] == 0 || ids[0] == ids[1] {
		t.Fatalf("AllOrganizationIDs() = %#v, %v", ids, err)
	}
}

func TestScopeReaderReturnsOnlySortedUniqueCurrentMembersOfRequestedRoots(t *testing.T) {
	fixture := newTopologyFixture(t)
	ctx := context.Background()
	if err := fixture.repository.CreateMemberships(ctx, []organization.Membership{
		{UserID: 40, OrganizationID: fixture.child.ID},
		{UserID: 20, OrganizationID: fixture.root.ID},
		{UserID: 40, OrganizationID: fixture.root.ID},
		{UserID: 10, OrganizationID: fixture.outside.ID},
		{UserID: 30, OrganizationID: fixture.child.ID},
	}); err != nil {
		t.Fatal(err)
	}
	reader := organization.NewScopeReader(fixture.repository, organization.NewHierarchy(fixture.repository))
	for _, test := range []struct {
		roots []uint
		want  []uint
	}{
		{[]uint{fixture.child.ID, fixture.root.ID, fixture.child.ID, 0}, []uint{20, 30, 40}},
		{[]uint{fixture.leaf.ID}, []uint{}},
		{[]uint{0}, []uint{}},
		{nil, []uint{}},
	} {
		got, err := reader.CurrentMemberUserIDsByOrganizations(ctx, test.roots)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Fatalf("current members for %v = %v, %v; want %v", test.roots, got, err, test.want)
		}
	}
}

func TestScopeReaderResolvesOrganizationNamesByIDs(t *testing.T) {
	fixture := newTopologyFixture(t)
	ctx := context.Background()
	reader := organization.NewScopeReader(fixture.repository, organization.NewHierarchy(fixture.repository))
	empty, err := reader.OrganizationNames(ctx, []uint{0})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty OrganizationNames = %#v err=%v", empty, err)
	}
	got, err := reader.OrganizationNames(ctx, []uint{fixture.child.ID, fixture.root.ID, fixture.child.ID, 999999})
	if err != nil {
		t.Fatalf("OrganizationNames() err = %v", err)
	}
	want := map[uint]string{
		fixture.root.ID:  fixture.root.Name,
		fixture.child.ID: fixture.child.Name,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("OrganizationNames() = %#v, want %#v", got, want)
	}
}

func TestScopeReaderListsAllOrganizationSummariesAndUserOrganizationFacts(t *testing.T) {
	fixture := newTopologyFixture(t)
	ctx := context.Background()
	if err := fixture.repository.CreateMemberships(ctx, []organization.Membership{
		{UserID: 7, OrganizationID: fixture.root.ID},
		{UserID: 7, OrganizationID: fixture.child.ID},
		{UserID: 9, OrganizationID: fixture.outside.ID},
	}); err != nil {
		t.Fatalf("create memberships: %v", err)
	}
	reader := organization.NewScopeReader(fixture.repository, organization.NewHierarchy(fixture.repository))

	summaries, err := reader.AllOrganizationSummaries(ctx)
	if err != nil {
		t.Fatalf("AllOrganizationSummaries() err = %v", err)
	}
	gotNames := map[uint]string{}
	for _, summary := range summaries {
		gotNames[summary.ID] = summary.Name
	}
	if len(summaries) != 4 || gotNames[fixture.root.ID] != fixture.root.Name || gotNames[fixture.outside.ID] != fixture.outside.Name {
		t.Fatalf("AllOrganizationSummaries() = %#v", summaries)
	}

	facts, err := reader.UserOrganizationFacts(ctx, []uint{7, 9})
	if err != nil {
		t.Fatalf("UserOrganizationFacts() err = %v", err)
	}
	if len(facts) != 3 {
		t.Fatalf("UserOrganizationFacts() = %#v, want 3 facts", facts)
	}
	byUser := map[uint][]uint{}
	for _, fact := range facts {
		byUser[fact.UserID] = append(byUser[fact.UserID], fact.OrganizationID)
	}
	if !reflect.DeepEqual(byUser[7], []uint{fixture.root.ID, fixture.child.ID}) || !reflect.DeepEqual(byUser[9], []uint{fixture.outside.ID}) {
		t.Fatalf("UserOrganizationFacts grouped = %#v", byUser)
	}
}
