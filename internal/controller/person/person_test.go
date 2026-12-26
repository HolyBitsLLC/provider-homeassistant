package person

import (
	"context"
	"errors"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

func strPtr(s string) *string { return &s }

func clonePerson(p *ha.PersonEntry) *ha.PersonEntry {
	if p == nil {
		return nil
	}
	cp := *p
	if p.UserID != nil {
		v := *p.UserID
		cp.UserID = &v
	}
	cp.DeviceTrackers = append([]string(nil), p.DeviceTrackers...)
	if p.Picture != nil {
		v := *p.Picture
		cp.Picture = &v
	}
	return &cp
}

type fakePersonClient struct {
	storage   map[string]*ha.PersonEntry
	config    []ha.PersonEntry
	nextID    string
	created   []ha.PersonFields
	updated   []ha.PersonFields
	deleted   []string
	listErr   error
	createErr error
	updateErr error
	deleteErr error
}

func (f *fakePersonClient) ListPersons(_ context.Context) (*ha.PersonList, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := &ha.PersonList{Config: make([]ha.PersonEntry, len(f.config))}
	copy(out.Config, f.config)
	for _, p := range f.storage {
		out.Storage = append(out.Storage, *clonePerson(p))
	}
	return out, nil
}

func (f *fakePersonClient) CreatePerson(_ context.Context, fields ha.PersonFields) (*ha.PersonEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	id := f.nextID
	if id == "" {
		id = "alice"
	}
	entry := &ha.PersonEntry{ID: id, Name: fields.Name, UserID: fields.UserID, DeviceTrackers: append([]string(nil), fields.DeviceTrackers...)}
	if f.storage == nil {
		f.storage = map[string]*ha.PersonEntry{}
	}
	f.storage[id] = entry
	return clonePerson(entry), nil
}

func (f *fakePersonClient) UpdatePerson(_ context.Context, personID string, fields ha.PersonFields) (*ha.PersonEntry, error) {
	f.updated = append(f.updated, fields)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	entry, ok := f.storage[personID]
	if !ok {
		return nil, errors.New("not found")
	}
	entry.Name = fields.Name
	entry.UserID = nil
	if fields.UserID != nil {
		v := *fields.UserID
		entry.UserID = &v
	}
	entry.DeviceTrackers = append([]string(nil), fields.DeviceTrackers...)
	return clonePerson(entry), nil
}

func (f *fakePersonClient) DeletePerson(_ context.Context, personID string) error {
	f.deleted = append(f.deleted, personID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.storage, personID)
	return nil
}

func TestPersonLifecycle(t *testing.T) {
	ctx := context.Background()
	fake := &fakePersonClient{storage: map[string]*ha.PersonEntry{}, nextID: "alice"}
	ext := &external{client: fake}
	cr := &v1alpha1.Person{
		ObjectMeta: metav1.ObjectMeta{Name: "alice", Namespace: "crossplane-system"},
		Spec: v1alpha1.PersonSpec{ForProvider: v1alpha1.PersonParameters{
			Name: "Alice", UserID: strPtr("user-1"), DeviceTrackers: []string{"device_tracker.phone", "device_tracker.car"},
		}},
	}

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "alice" {
		t.Errorf("external-name = %q, want alice", meta.GetExternalName(cr))
	}
	if cr.Status.AtProvider.ID != "alice" || cr.Status.AtProvider.Name != "Alice" ||
		cr.Status.AtProvider.UserID == nil || *cr.Status.AtProvider.UserID != "user-1" ||
		len(cr.Status.AtProvider.DeviceTrackers) != 2 {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if len(fake.created) != 1 || fake.created[0].Name != "Alice" || fake.created[0].UserID == nil || *fake.created[0].UserID != "user-1" {
		t.Errorf("created = %+v", fake.created)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready condition not Available")
	}

	// Device trackers compare as a set.
	cr.Spec.ForProvider.DeviceTrackers = []string{"device_tracker.car", "device_tracker.phone"}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(reordered trackers) = %+v, %v; want up to date", obs, err)
	}
	// Drift: change name and add tracker.
	cr.Spec.ForProvider.Name = "Alice Smith"
	cr.Spec.ForProvider.DeviceTrackers = append(cr.Spec.ForProvider.DeviceTrackers, "device_tracker.watch")
	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fake.updated) != 1 || fake.updated[0].Name != "Alice Smith" || len(fake.updated[0].DeviceTrackers) != 3 {
		t.Errorf("updated = %+v", fake.updated)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(converged) = %+v, %v", obs, err)
	}

	// Clear user link and trackers: empty string userId means no user.
	cr.Spec.ForProvider.UserID = strPtr("")
	cr.Spec.ForProvider.DeviceTrackers = []string{}
	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(clears) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(clears) error: %v", err)
	}
	last := fake.updated[len(fake.updated)-1]
	if last.UserID != nil {
		t.Errorf("update user_id = %v, want nil", last.UserID)
	}
	if last.DeviceTrackers == nil || len(last.DeviceTrackers) != 0 {
		t.Errorf("update device_trackers = %v, want empty non-nil", last.DeviceTrackers)
	}
	if cr.Status.AtProvider.UserID != nil || len(cr.Status.AtProvider.DeviceTrackers) != 0 {
		t.Errorf("status after clears = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after clears) = %+v, %v", obs, err)
	}

	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "alice" {
		t.Errorf("deleted = %v", fake.deleted)
	}
	if _, ok := fake.storage["alice"]; ok {
		t.Errorf("person still present after delete")
	}
}

func TestPersonAdoptionYAMLAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakePersonClient{
		storage: map[string]*ha.PersonEntry{"bob": {ID: "bob", Name: "Bob", DeviceTrackers: []string{"device_tracker.bob"}}},
		config:  []ha.PersonEntry{{ID: "yaml-person", Name: "YAML"}},
	}
	ext := &external{client: fake}
	adopt := &v1alpha1.Person{
		ObjectMeta: metav1.ObjectMeta{
			Name: "bob", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "bob"},
		},
		Spec: v1alpha1.PersonSpec{ForProvider: v1alpha1.PersonParameters{Name: "Bob", DeviceTrackers: []string{"device_tracker.bob"}}},
	}
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists+up-to-date", obs, err)
	}
	adopt.Annotations["crossplane.io/external-name"] = "yaml-person"
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("Observe(YAML person) error = %v, want read-only error", err)
	}
	adopt.Annotations["crossplane.io/external-name"] = "missing"
	if obs, err := ext.Observe(ctx, adopt); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(missing) = %+v, %v; want not exists", obs, err)
	}

	// Create errors and empty-name validation.
	fake.createErr = errors.New("User does not exist")
	fresh := &v1alpha1.Person{
		ObjectMeta: metav1.ObjectMeta{Name: "new"},
		Spec:       v1alpha1.PersonSpec{ForProvider: v1alpha1.PersonParameters{Name: "New", UserID: strPtr("bad")}},
	}
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "User does not exist") {
		t.Fatalf("Create(bad user) error = %v", err)
	}
	if meta.GetExternalName(fresh) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(fresh))
	}
	noName := &v1alpha1.Person{ObjectMeta: metav1.ObjectMeta{Name: "x"}}
	if _, err := ext.Observe(ctx, noName); err == nil {
		t.Fatalf("Observe(no name) error = nil")
	}
	if _, err := ext.Update(ctx, &v1alpha1.Person{ObjectMeta: metav1.ObjectMeta{Name: "x"}, Spec: v1alpha1.PersonSpec{ForProvider: v1alpha1.PersonParameters{Name: "X"}}}); err == nil {
		t.Fatalf("Update(no external-name) error = nil")
	}
	fake.listErr = errors.New("boom")
	adopt.Annotations["crossplane.io/external-name"] = "bob"
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(error) = nil")
	}
	noExt := &v1alpha1.Person{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
}
