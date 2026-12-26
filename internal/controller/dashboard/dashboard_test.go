package dashboard

import (
	"context"
	"errors"
	"strings"
	"testing"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func cloneDashboard(d *ha.DashboardEntry) *ha.DashboardEntry {
	if d == nil {
		return nil
	}
	cp := *d
	if d.Icon != nil {
		v := *d.Icon
		cp.Icon = &v
	}
	return &cp
}

type fakeDashboardClient struct {
	dashboards map[string]*ha.DashboardEntry
	configs    map[string][]byte
	created    []ha.DashboardFields
	updated    []ha.DashboardUpdate
	deleted    []string
	saved      []string
	configDels []string
	listErr    error
	createErr  error
	updateErr  error
	deleteErr  error
	configErr  error
	saveErr    error
}

func (f *fakeDashboardClient) ListDashboards(_ context.Context) ([]ha.DashboardEntry, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]ha.DashboardEntry, 0, len(f.dashboards))
	for _, d := range f.dashboards {
		out = append(out, *cloneDashboard(d))
	}
	return out, nil
}

func (f *fakeDashboardClient) CreateDashboard(_ context.Context, fields ha.DashboardFields) (*ha.DashboardEntry, error) {
	f.created = append(f.created, fields)
	if f.createErr != nil {
		return nil, f.createErr
	}
	if f.dashboards == nil {
		f.dashboards = map[string]*ha.DashboardEntry{}
	}
	if existing, ok := f.dashboards[fields.URLPath]; ok && existing != nil {
		return nil, errors.New("url_already_exists")
	}
	entry := &ha.DashboardEntry{
		ID: fields.URLPath, URLPath: fields.URLPath, Title: fields.Title,
		ShowInSidebar: true, RequireAdmin: false, Mode: ha.LovelaceModeStorage,
	}
	if fields.Icon != nil && *fields.Icon != "" {
		entry.Icon = strPtr(*fields.Icon)
	}
	if fields.ShowInSidebar != nil {
		entry.ShowInSidebar = *fields.ShowInSidebar
	}
	if fields.RequireAdmin != nil {
		entry.RequireAdmin = *fields.RequireAdmin
	}
	f.dashboards[fields.URLPath] = entry
	return cloneDashboard(entry), nil
}

func (f *fakeDashboardClient) UpdateDashboard(_ context.Context, dashboardID string, update ha.DashboardUpdate) (*ha.DashboardEntry, error) {
	f.updated = append(f.updated, update)
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	entry, ok := f.dashboards[dashboardID]
	if !ok || entry == nil {
		return nil, errors.New("not_found")
	}
	entry.Title = update.Title
	if update.Icon != nil {
		if update.Icon.Value == nil {
			entry.Icon = nil
		} else {
			entry.Icon = strPtr(*update.Icon.Value)
		}
	}
	if update.ShowInSidebar != nil {
		entry.ShowInSidebar = *update.ShowInSidebar
	}
	if update.RequireAdmin != nil {
		entry.RequireAdmin = *update.RequireAdmin
	}
	return cloneDashboard(entry), nil
}

func (f *fakeDashboardClient) DeleteDashboard(_ context.Context, dashboardID string) error {
	f.deleted = append(f.deleted, dashboardID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	delete(f.dashboards, dashboardID)
	delete(f.configs, dashboardID)
	return nil
}

func (f *fakeDashboardClient) GetDashboardConfig(_ context.Context, urlPath string) ([]byte, bool, error) {
	if f.configErr != nil {
		return nil, false, f.configErr
	}
	cfg, ok := f.configs[urlPath]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), cfg...), true, nil
}

func (f *fakeDashboardClient) SaveDashboardConfig(_ context.Context, urlPath string, config []byte) error {
	f.saved = append(f.saved, urlPath)
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.configs == nil {
		f.configs = map[string][]byte{}
	}
	f.configs[urlPath] = append([]byte(nil), config...)
	return nil
}

func (f *fakeDashboardClient) DeleteDashboardConfig(_ context.Context, urlPath string) error {
	f.configDels = append(f.configDels, urlPath)
	delete(f.configs, urlPath)
	return nil
}

func rawJSON(s string) *apiextensionsv1.JSON {
	return &apiextensionsv1.JSON{Raw: []byte(s)}
}

func newCR(config *apiextensionsv1.JSON) *v1alpha1.Dashboard {
	return &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{Name: "my-dash", Namespace: "crossplane-system"},
		Spec: v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{
			URLPath: "my-dash", Title: "My Dashboard",
			Icon: strPtr("mdi:view-dashboard"), ShowInSidebar: boolPtr(true), RequireAdmin: boolPtr(false),
			Config: config,
		}},
	}
}

func TestDashboardLifecycleWithConfig(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDashboardClient{
		dashboards: map[string]*ha.DashboardEntry{},
		configs:    map[string][]byte{},
	}
	ext := &external{client: fake}
	cr := newCR(rawJSON(`{"views":[{"title":"Home","cards":[]}]}`))

	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if meta.GetExternalName(cr) != "my-dash" {
		t.Errorf("external-name = %q, want my-dash", meta.GetExternalName(cr))
	}
	if len(fake.created) != 1 || fake.created[0].URLPath != "my-dash" || fake.created[0].Title != "My Dashboard" ||
		fake.created[0].Icon == nil || *fake.created[0].Icon != "mdi:view-dashboard" ||
		fake.created[0].ShowInSidebar == nil || !*fake.created[0].ShowInSidebar ||
		fake.created[0].RequireAdmin == nil || *fake.created[0].RequireAdmin {
		t.Errorf("created fields = %+v", fake.created)
	}
	if len(fake.saved) != 1 || fake.saved[0] != "my-dash" {
		t.Errorf("saved configs = %v", fake.saved)
	}
	if cr.Status.AtProvider.ID != "my-dash" || cr.Status.AtProvider.URLPath != "my-dash" || cr.Status.AtProvider.Title != "My Dashboard" ||
		cr.Status.AtProvider.Mode != ha.LovelaceModeStorage || !cr.Status.AtProvider.ShowInSidebar || cr.Status.AtProvider.RequireAdmin ||
		!cr.Status.AtProvider.ConfigPresent || cr.Status.AtProvider.Icon == nil || *cr.Status.AtProvider.Icon != "mdi:view-dashboard" {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists+up-to-date", obs, err)
	}
	if !cr.Status.GetCondition(xpv1.TypeReady).Equal(xpv1.Available()) {
		t.Errorf("Ready not Available")
	}

	// Config comparison is semantic (key order/whitespace insensitive).
	fake.configs["my-dash"] = []byte(`{ "views" : [ {"cards": [], "title": "Home"} ] }`)
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(reordered config) = %+v, %v; want up to date", obs, err)
	}
	// Config drift triggers Update and saves config.
	cr.Spec.ForProvider.Config = rawJSON(`{"views":[{"title":"Updated","cards":[]}]}`)
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(config drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(config) error: %v", err)
	}
	if len(fake.saved) != 2 || !strings.Contains(string(fake.configs["my-dash"]), "Updated") {
		t.Errorf("saved = %v, configs = %s", fake.saved, fake.configs["my-dash"])
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(config converged) = %+v, %v", obs, err)
	}

	// Metadata drift: title, sidebar/admin flags, and clearing the icon.
	cr.Spec.ForProvider.Title = "Renamed"
	cr.Spec.ForProvider.ShowInSidebar = boolPtr(false)
	cr.Spec.ForProvider.RequireAdmin = boolPtr(true)
	cr.Spec.ForProvider.Icon = strPtr("")
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(metadata drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(metadata) error: %v", err)
	}
	lastUpd := fake.updated[len(fake.updated)-1]
	if lastUpd.Title != "Renamed" || lastUpd.ShowInSidebar == nil || *lastUpd.ShowInSidebar ||
		lastUpd.RequireAdmin == nil || !*lastUpd.RequireAdmin || lastUpd.Icon == nil || lastUpd.Icon.Value != nil {
		t.Errorf("metadata update = %+v", lastUpd)
	}
	entry := fake.dashboards["my-dash"]
	if entry.Icon != nil || entry.ShowInSidebar || !entry.RequireAdmin || entry.Title != "Renamed" {
		t.Errorf("dashboard entry after update = %+v", entry)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(metadata converged) = %+v, %v", obs, err)
	}
	if cr.Status.AtProvider.Icon != nil || cr.Status.AtProvider.ShowInSidebar || !cr.Status.AtProvider.RequireAdmin {
		t.Errorf("status after metadata update = %+v", cr.Status.AtProvider)
	}

	// Delete removes dashboard (and its config).
	if _, err := ext.Delete(ctx, cr); err != nil {
		t.Fatalf("Delete() error: %v", err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "my-dash" {
		t.Errorf("deleted = %v", fake.deleted)
	}
	if _, ok := fake.dashboards["my-dash"]; ok {
		t.Errorf("dashboard still present")
	}
	if _, ok := fake.configs["my-dash"]; ok {
		t.Errorf("config still present")
	}
}

func TestDashboardUnmanagedMetadataAndConfig(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDashboardClient{
		dashboards: map[string]*ha.DashboardEntry{},
		configs:    map[string][]byte{},
	}
	ext := &external{client: fake}
	cr := &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{Name: "plain", Namespace: "crossplane-system"},
		Spec:       v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{URLPath: "plain-dash", Title: "Plain"}},
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if len(fake.saved) != 0 {
		t.Errorf("Create saved unmanaged config: %v", fake.saved)
	}
	if fake.created[0].Icon != nil || fake.created[0].ShowInSidebar != nil || fake.created[0].RequireAdmin != nil {
		t.Errorf("Create sent unmanaged optional fields: %+v", fake.created[0])
	}
	if cr.Status.AtProvider.ConfigPresent {
		t.Errorf("status configPresent = true, want false")
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists+up-to-date", obs, err)
	}

	// Out-of-band metadata and config changes are ignored while unmanaged.
	fake.dashboards["plain-dash"].Icon = strPtr("mdi:home")
	fake.dashboards["plain-dash"].ShowInSidebar = false
	fake.dashboards["plain-dash"].RequireAdmin = true
	fake.configs["plain-dash"] = []byte(`{"views":[]}`)
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(unmanaged changes) = %+v, %v; want up to date", obs, err)
	}
	if !cr.Status.AtProvider.ConfigPresent || cr.Status.AtProvider.Icon == nil || *cr.Status.AtProvider.Icon != "mdi:home" {
		t.Errorf("status did not reflect observed state: %+v", cr.Status.AtProvider)
	}
	// Config-only drift after config becomes managed: metadata nil fields are
	// still not sent on update.
	cr.Spec.ForProvider.Config = rawJSON(`{"views":[{"title":"One"}]}`)
	if obs, err := ext.Observe(ctx, cr); err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(config managed drift) = %+v, %v", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	upd := fake.updated[len(fake.updated)-1]
	if upd.Icon != nil || upd.ShowInSidebar != nil || upd.RequireAdmin != nil {
		t.Errorf("Update sent unmanaged fields: %+v", upd)
	}
	if fake.dashboards["plain-dash"].ShowInSidebar != false || fake.dashboards["plain-dash"].RequireAdmin != true {
		t.Errorf("unmanaged metadata changed: %+v", fake.dashboards["plain-dash"])
	}
}

func TestDashboardAdoptionYAMLAndErrors(t *testing.T) {
	ctx := context.Background()
	fake := &fakeDashboardClient{
		dashboards: map[string]*ha.DashboardEntry{
			"adopt-dash": {ID: "adopt-dash", URLPath: "adopt-dash", Title: "Adopt", ShowInSidebar: true, RequireAdmin: false, Mode: ha.LovelaceModeStorage},
			"yaml-dash":  {URLPath: "yaml-dash", Title: "YAML", ShowInSidebar: true, RequireAdmin: false, Mode: ha.LovelaceModeYAML},
		},
		configs: map[string][]byte{"adopt-dash": []byte(`{"views":[]}`)},
	}
	ext := &external{client: fake}
	adopt := &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{
			Name: "adopt", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "adopt-dash"},
		},
		Spec: v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{URLPath: "adopt-dash", Title: "Adopt"}},
	}
	if obs, err := ext.Observe(ctx, adopt); err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt) = %+v, %v; want exists+up-to-date", obs, err)
	}
	if !adopt.Status.AtProvider.ConfigPresent {
		t.Errorf("status configPresent = false, want true")
	}
	adopt.Annotations["crossplane.io/external-name"] = "other"
	if _, err := ext.Observe(ctx, adopt); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("Observe(mismatch) error = %v", err)
	}

	// YAML dashboards must never be targeted.
	yamlCR := &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{
			Name: "yaml", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "yaml-dash"},
		},
		Spec: v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{URLPath: "yaml-dash", Title: "YAML"}},
	}
	if _, err := ext.Observe(ctx, yamlCR); err == nil || !strings.Contains(err.Error(), "YAML") {
		t.Fatalf("Observe(YAML) error = %v, want YAML rejection", err)
	}
	if _, err := ext.Update(ctx, yamlCR); err == nil || !strings.Contains(err.Error(), "YAML") {
		t.Fatalf("Update(YAML) error = %v, want YAML rejection", err)
	}
	if _, err := ext.Delete(ctx, yamlCR); err == nil || !strings.Contains(err.Error(), "YAML") {
		t.Fatalf("Delete(YAML) error = %v, want YAML rejection", err)
	}
	if len(fake.deleted) != 0 {
		t.Errorf("Delete targeted YAML dashboard: %v", fake.deleted)
	}

	// Fresh Create validation: hyphen, invalid config object.
	noHyphen := &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{Name: "single"},
		Spec:       v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{URLPath: "singleword", Title: "Single"}},
	}
	if _, err := ext.Create(ctx, noHyphen); err == nil || !strings.Contains(err.Error(), "hyphen") {
		t.Fatalf("Create(no hyphen) error = %v", err)
	}
	badCfg := newCR(rawJSON(`["not","object"]`))
	if _, err := ext.Observe(ctx, badCfg); err == nil || !strings.Contains(err.Error(), "JSON object") {
		t.Fatalf("Observe(invalid config) error = %v", err)
	}
	if _, err := ext.Observe(ctx, &v1alpha1.Dashboard{ObjectMeta: metav1.ObjectMeta{Name: "x"}}); err == nil {
		t.Fatalf("Observe(empty spec) error = nil")
	}

	// Config save failure after dashboard creation keeps external-name so retry
	// observes the dashboard and saves config via Update.
	fake.saveErr = errors.New("boom")
	fresh := newCR(rawJSON(`{"views":[]}`))
	if _, err := ext.Create(ctx, fresh); err == nil || !strings.Contains(err.Error(), "dashboard created but cannot save") {
		t.Fatalf("Create(save error) = %v", err)
	}
	if meta.GetExternalName(fresh) != "my-dash" {
		t.Errorf("external-name after partial create = %q", meta.GetExternalName(fresh))
	}
	if _, ok := fake.dashboards["my-dash"]; !ok {
		t.Fatalf("dashboard was not created")
	}
	fake.saveErr = nil
	if obs, err := ext.Observe(ctx, fresh); err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(partial) = %+v, %v; want exists+drift", obs, err)
	}
	if _, err := ext.Update(ctx, fresh); err != nil {
		t.Fatalf("Update(partial retry) error: %v", err)
	}
	if obs, err := ext.Observe(ctx, fresh); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(partial converged) = %+v, %v", obs, err)
	}

	// Create HA error: external-name not set.
	fake.createErr = errors.New("url_already_exists")
	failCreate := &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{Name: "dup"},
		Spec:       v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{URLPath: "dup-dash", Title: "Dup"}},
	}
	if _, err := ext.Create(ctx, failCreate); err == nil {
		t.Fatalf("Create(HA error) = nil")
	}
	if meta.GetExternalName(failCreate) != "" {
		t.Errorf("external-name set on failed create: %q", meta.GetExternalName(failCreate))
	}
	fake.createErr = nil

	// Update missing dashboard and Delete missing dashboard.
	missing := &v1alpha1.Dashboard{
		ObjectMeta: metav1.ObjectMeta{
			Name: "missing", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "gone-dash"},
		},
		Spec: v1alpha1.DashboardSpec{ForProvider: v1alpha1.DashboardParameters{URLPath: "gone-dash", Title: "Gone"}},
	}
	if _, err := ext.Update(ctx, missing); err == nil {
		t.Fatalf("Update(missing) = nil")
	}
	if _, err := ext.Delete(ctx, missing); err != nil {
		t.Fatalf("Delete(missing) error: %v", err)
	}
	noExt := &v1alpha1.Dashboard{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noExt); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
	fake.listErr = errors.New("boom")
	if _, err := ext.Observe(ctx, adopt); err == nil {
		t.Fatalf("Observe(list error) = nil")
	}
}
