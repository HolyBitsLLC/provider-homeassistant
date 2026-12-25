package user

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

type credCall struct {
	userID   string
	username string
	password string
}

type fakeUserClient struct {
	users           []ha.HAUser
	nextID          string
	createCalls     int
	createGroups    []string
	createLocalOnly bool
	updateCalls     []ha.UserUpdateParams
	credCalls       []credCall
	changeUserCalls []string
	changePassCalls []string
	deleteCalls     []string
	createErr       error
	deleteErr       error
}

func cloneUser(u ha.HAUser) ha.HAUser {
	cp := u
	if u.Username != nil {
		v := *u.Username
		cp.Username = &v
	}
	cp.GroupIDs = append([]string(nil), u.GroupIDs...)
	cp.Credentials = append([]ha.Credential(nil), u.Credentials...)
	return cp
}

func (f *fakeUserClient) ListUsers(_ context.Context) ([]ha.HAUser, error) {
	out := make([]ha.HAUser, len(f.users))
	for i := range f.users {
		out[i] = cloneUser(f.users[i])
	}
	return out, nil
}

func (f *fakeUserClient) find(id string) int {
	for i := range f.users {
		if f.users[i].ID == id {
			return i
		}
	}
	return -1
}

func (f *fakeUserClient) CreateUser(_ context.Context, name string, groupIDs []string, localOnly bool) (*ha.HAUser, error) {
	f.createCalls++
	f.createGroups = append([]string(nil), groupIDs...)
	f.createLocalOnly = localOnly
	if f.createErr != nil {
		return nil, f.createErr
	}
	u := ha.HAUser{ID: f.nextID, Name: name, GroupIDs: append([]string(nil), groupIDs...), LocalOnly: localOnly, IsActive: true}
	f.users = append(f.users, u)
	cp := cloneUser(u)
	return &cp, nil
}

func (f *fakeUserClient) UpdateUser(_ context.Context, userID string, p ha.UserUpdateParams) (*ha.HAUser, error) {
	f.updateCalls = append(f.updateCalls, p)
	i := f.find(userID)
	if i < 0 {
		return nil, errors.New("not found")
	}
	f.users[i].Name = p.Name
	f.users[i].IsActive = p.IsActive
	f.users[i].GroupIDs = append([]string(nil), p.GroupIDs...)
	f.users[i].LocalOnly = p.LocalOnly
	cp := cloneUser(f.users[i])
	return &cp, nil
}

func (f *fakeUserClient) DeleteUser(_ context.Context, userID string) error {
	f.deleteCalls = append(f.deleteCalls, userID)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if i := f.find(userID); i >= 0 {
		f.users = append(f.users[:i], f.users[i+1:]...)
	}
	return nil
}

func (f *fakeUserClient) CreateHomeAssistantCredential(_ context.Context, userID, username, password string) error {
	f.credCalls = append(f.credCalls, credCall{userID: userID, username: username, password: password})
	i := f.find(userID)
	if i < 0 {
		return errors.New("not found")
	}
	f.users[i].Username = &username
	f.users[i].Credentials = append(f.users[i].Credentials, ha.Credential{Type: "homeassistant"})
	return nil
}

func (f *fakeUserClient) ChangeHomeAssistantUsername(_ context.Context, userID, username string) error {
	f.changeUserCalls = append(f.changeUserCalls, username)
	i := f.find(userID)
	if i < 0 {
		return errors.New("not found")
	}
	f.users[i].Username = &username
	return nil
}

func (f *fakeUserClient) ChangeHomeAssistantPassword(_ context.Context, userID, password string) error {
	f.changePassCalls = append(f.changePassCalls, password)
	return nil
}

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := corev1.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	if err := v1alpha1.SchemeBuilder.AddToScheme(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestUserGroupMapping(t *testing.T) {
	idCases := map[string]string{
		"":          ha.GroupIDUser,
		"user":      ha.GroupIDUser,
		"admin":     ha.GroupIDAdmin,
		"read-only": ha.GroupIDReadOnly,
	}
	for in, want := range idCases {
		got, err := GroupID(in)
		if err != nil || got != want {
			t.Errorf("GroupID(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := GroupID("owner"); err == nil {
		t.Errorf("GroupID(owner) error = nil, want unsupported")
	}
	nameCases := []struct {
		ids  []string
		want string
	}{
		{[]string{"system-admin"}, "admin"},
		{[]string{"system-users"}, "user"},
		{[]string{"system-read-only"}, "read-only"},
		{[]string{"system-users", "system-admin"}, "admin"},
		{[]string{"unknown"}, ""},
		{nil, ""},
	}
	for _, tc := range nameCases {
		if got := GroupName(tc.ids); got != tc.want {
			t.Errorf("GroupName(%v) = %q, want %q", tc.ids, got, tc.want)
		}
	}
}

func newHermesFixture(t *testing.T) (*external, *fakeUserClient, *v1alpha1.User) {
	t.Helper()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-password", Namespace: "crossplane-system", ResourceVersion: "1"},
		Data:       map[string][]byte{"password": []byte("hunter2-super-secret")},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()
	fakeClient := &fakeUserClient{nextID: "u-hermes"}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: "hermes-agent", Namespace: "crossplane-system"},
		Spec: v1alpha1.UserSpec{ForProvider: v1alpha1.UserParameters{
			Name:              "Hermes Agent",
			Username:          strPtr("hermes"),
			PasswordSecretRef: &v1alpha1.SecretKeySelector{Name: "hermes-password", Key: "password"},
			Group:             "user",
			LocalOnly:         boolPtr(true),
		}},
	}
	return ext, fakeClient, cr
}

func TestUserCreateHermesNonAdminWithPasswordSecret(t *testing.T) {
	ctx := context.Background()
	ext, fakeClient, cr := newHermesFixture(t)

	obs, err := ext.Observe(ctx, cr)
	if err != nil || obs.ResourceExists {
		t.Fatalf("Observe(fresh) = %+v, %v; want not exists", obs, err)
	}
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}
	if got := meta.GetExternalName(cr); got != "u-hermes" {
		t.Errorf("external-name = %q, want u-hermes", got)
	}
	if fakeClient.createCalls != 1 || !reflect.DeepEqual(fakeClient.createGroups, []string{ha.GroupIDUser}) || !fakeClient.createLocalOnly {
		t.Errorf("create calls=%d groups=%v localOnly=%v; want 1 call, [system-users], true", fakeClient.createCalls, fakeClient.createGroups, fakeClient.createLocalOnly)
	}
	if len(fakeClient.credCalls) != 1 {
		t.Fatalf("credential create calls = %d, want 1", len(fakeClient.credCalls))
	}
	cred := fakeClient.credCalls[0]
	if cred.userID != "u-hermes" || cred.username != "hermes" || cred.password != "hunter2-super-secret" {
		t.Errorf("credential create call = %+v", cred)
	}
	p := cr.Status.AtProvider
	if p.UserID != "u-hermes" || p.Username != "hermes" || p.Group != "user" || p.IsAdmin || !p.IsActive || !p.LocalOnly || !p.HasCredentials || !p.HasPasswordLogin || p.PasswordSecretResourceVersion != "1" {
		t.Errorf("status atProvider = %+v", p)
	}
	b, _ := json.Marshal(cr.Status)
	if strings.Contains(string(b), "hunter2-super-secret") {
		t.Errorf("status leaked password: %s", b)
	}

	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe() = %+v, %v; want exists and up to date", obs, err)
	}
}

func TestUserUpdateFieldsPasswordRotationAndUsername(t *testing.T) {
	ctx := context.Background()
	ext, fakeClient, cr := newHermesFixture(t)
	if _, err := ext.Create(ctx, cr); err != nil {
		t.Fatalf("Create() error: %v", err)
	}

	// Metadata drift.
	cr.Spec.ForProvider.Name = "Hermes Renamed"
	cr.Spec.ForProvider.Group = "read-only"
	cr.Spec.ForProvider.IsActive = boolPtr(false)
	cr.Spec.ForProvider.LocalOnly = boolPtr(false)
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.updateCalls) != 1 {
		t.Fatalf("UpdateUser calls = %d, want 1", len(fakeClient.updateCalls))
	}
	up := fakeClient.updateCalls[0]
	if up.Name != "Hermes Renamed" || up.IsActive || up.LocalOnly || !reflect.DeepEqual(up.GroupIDs, []string{ha.GroupIDReadOnly}) {
		t.Errorf("UpdateUser params = %+v", up)
	}
	p := cr.Status.AtProvider
	if p.Group != "read-only" || p.IsAdmin || p.IsActive || p.LocalOnly {
		t.Errorf("status after update = %+v", p)
	}
	if len(fakeClient.changePassCalls) != 0 {
		t.Errorf("password changed without secret rotation: %v", fakeClient.changePassCalls)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after update) = %+v, %v; want up to date", obs, err)
	}

	// Rotate the password Secret: resourceVersion changes -> Update changes password.
	secret := &corev1.Secret{}
	if err := ext.kube.Get(ctx, types.NamespacedName{Name: "hermes-password", Namespace: "crossplane-system"}, secret); err != nil {
		t.Fatal(err)
	}
	secret.Data["password"] = []byte("rotated-super-secret")
	if err := ext.kube.Update(ctx, secret); err != nil {
		t.Fatalf("update secret: %v", err)
	}
	rotatedRV := secret.ResourceVersion
	obs, err = ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(rotated secret) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(rotated) error: %v", err)
	}
	if len(fakeClient.changePassCalls) != 1 || fakeClient.changePassCalls[0] != "rotated-super-secret" {
		t.Errorf("change password calls = %v", fakeClient.changePassCalls)
	}
	if cr.Status.AtProvider.PasswordSecretResourceVersion != rotatedRV {
		t.Errorf("status password RV = %q, want %q", cr.Status.AtProvider.PasswordSecretResourceVersion, rotatedRV)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after rotation update) = %+v, %v; want up to date", obs, err)
	}

	// Changing username renames the login and sets the supplied password.
	cr.Spec.ForProvider.Username = strPtr("hermes2")
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(username drift) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update(username) error: %v", err)
	}
	if len(fakeClient.changeUserCalls) != 1 || fakeClient.changeUserCalls[0] != "hermes2" {
		t.Errorf("change username calls = %v", fakeClient.changeUserCalls)
	}
	if cr.Status.AtProvider.Username != "hermes2" {
		t.Errorf("status username = %q, want hermes2", cr.Status.AtProvider.Username)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after rename) = %+v, %v; want up to date", obs, err)
	}
}

func TestUserCreateErrorsBeforeCreatingUser(t *testing.T) {
	ctx := context.Background()
	ext, fakeClient, cr := newHermesFixture(t)
	cr.Spec.ForProvider.PasswordSecretRef = nil
	if _, err := ext.Create(ctx, cr); err == nil || !strings.Contains(err.Error(), "passwordSecretRef is required") {
		t.Fatalf("Create(no secret ref) error = %v", err)
	}
	if fakeClient.createCalls != 0 {
		t.Errorf("CreateUser called before credential validation")
	}

	cr.Spec.ForProvider.PasswordSecretRef = &v1alpha1.SecretKeySelector{Name: "missing", Key: "password"}
	if _, err := ext.Create(ctx, cr); err == nil || !strings.Contains(err.Error(), "cannot read passwordSecretRef") {
		t.Fatalf("Create(missing secret) error = %v", err)
	}
	if fakeClient.createCalls != 0 {
		t.Errorf("CreateUser called despite missing password Secret")
	}

	// Secret with the wrong key: error names key/secret but never leaks values.
	wrongKey := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "wrong-key", Namespace: "crossplane-system"},
		Data:       map[string][]byte{"other": []byte("wrong-key-secret-value")},
	}
	if err := ext.kube.Create(ctx, wrongKey); err != nil {
		t.Fatal(err)
	}
	cr.Spec.ForProvider.PasswordSecretRef = &v1alpha1.SecretKeySelector{Name: "wrong-key", Key: "password"}
	_, err := ext.Create(ctx, cr)
	if err == nil || !strings.Contains(err.Error(), "has no key") {
		t.Fatalf("Create(wrong key) error = %v", err)
	}
	if strings.Contains(err.Error(), "wrong-key-secret-value") {
		t.Errorf("error leaked secret data: %v", err)
	}
}

func TestUserAdoptionAdminAndCredentialRotation(t *testing.T) {
	ctx := context.Background()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "owner-password", Namespace: "crossplane-system", ResourceVersion: "5"},
		Data:       map[string][]byte{"password": []byte("owner-secret-pw")},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()
	fakeClient := &fakeUserClient{users: []ha.HAUser{{
		ID: "u-owner", Name: "Owner", Username: strPtr("owner"), IsOwner: true, IsActive: true,
		GroupIDs:    []string{ha.GroupIDAdmin},
		Credentials: []ha.Credential{{Type: "homeassistant"}},
	}}}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Name: "owner", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "u-owner"},
		},
		Spec: v1alpha1.UserSpec{ForProvider: v1alpha1.UserParameters{
			Name:              "Owner",
			Username:          strPtr("owner"),
			PasswordSecretRef: &v1alpha1.SecretKeySelector{Name: "owner-password", Key: "password"},
			Group:             "admin",
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || !obs.ResourceUpToDate {
		t.Fatalf("Observe(adopt admin) = %+v, %v; want exists and up to date", obs, err)
	}
	p := cr.Status.AtProvider
	if p.Group != "admin" || !p.IsAdmin || !p.IsOwner || !p.HasCredentials || !p.HasPasswordLogin || p.PasswordSecretResourceVersion != "5" {
		t.Errorf("status = %+v", p)
	}
	if len(fakeClient.changePassCalls) != 0 {
		t.Errorf("adoption changed password: %v", fakeClient.changePassCalls)
	}

	// Rotation requires ChangeHomeAssistantPassword (owner token).
	secret.Data["password"] = []byte("owner-rotated-pw")
	if err := kube.Update(ctx, secret); err != nil {
		t.Fatal(err)
	}
	obs, err = ext.Observe(ctx, cr)
	if err != nil || obs.ResourceUpToDate {
		t.Fatalf("Observe(rotation) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.changePassCalls) != 1 || fakeClient.changePassCalls[0] != "owner-rotated-pw" {
		t.Errorf("change password calls = %v", fakeClient.changePassCalls)
	}
	if len(fakeClient.changeUserCalls) != 0 {
		t.Errorf("unexpected username change: %v", fakeClient.changeUserCalls)
	}
}

func TestUserUpdateCreatesMissingLogin(t *testing.T) {
	ctx := context.Background()
	secret := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: "bot-password", Namespace: "crossplane-system", ResourceVersion: "3"},
		Data:       map[string][]byte{"password": []byte("bot-secret-pw")},
	}
	kube := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(secret).Build()
	fakeClient := &fakeUserClient{users: []ha.HAUser{{
		ID: "u-bot", Name: "Bot", IsActive: true, GroupIDs: []string{ha.GroupIDUser},
	}}}
	ext := &external{client: fakeClient, kube: kube, namespace: "crossplane-system"}
	cr := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Name: "bot", Namespace: "crossplane-system",
			Annotations: map[string]string{"crossplane.io/external-name": "u-bot"},
		},
		Spec: v1alpha1.UserSpec{ForProvider: v1alpha1.UserParameters{
			Name:              "Bot",
			Username:          strPtr("bot"),
			PasswordSecretRef: &v1alpha1.SecretKeySelector{Name: "bot-password", Key: "password"},
			Group:             "user",
		}},
	}
	obs, err := ext.Observe(ctx, cr)
	if err != nil || !obs.ResourceExists || obs.ResourceUpToDate {
		t.Fatalf("Observe(no login) = %+v, %v; want drift", obs, err)
	}
	if _, err := ext.Update(ctx, cr); err != nil {
		t.Fatalf("Update() error: %v", err)
	}
	if len(fakeClient.credCalls) != 1 || fakeClient.credCalls[0].username != "bot" || fakeClient.credCalls[0].password != "bot-secret-pw" {
		t.Errorf("credential calls = %+v", fakeClient.credCalls)
	}
	if len(fakeClient.changePassCalls) != 0 {
		t.Errorf("unexpected admin_change_password call: %v", fakeClient.changePassCalls)
	}
	if cr.Status.AtProvider.Username != "bot" || !cr.Status.AtProvider.HasPasswordLogin {
		t.Errorf("status = %+v", cr.Status.AtProvider)
	}
	if obs, err := ext.Observe(ctx, cr); err != nil || !obs.ResourceUpToDate {
		t.Fatalf("Observe(after login creation) = %+v, %v; want up to date", obs, err)
	}
}

func TestUserDeleteAndDeleteErrors(t *testing.T) {
	ctx := context.Background()
	fakeClient := &fakeUserClient{deleteErr: errors.New("cannot delete Home Assistant user u-owner: Home Assistant does not allow deleting the owner")}
	ext := &external{client: fakeClient}
	cr := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{
			Name: "owner", Annotations: map[string]string{"crossplane.io/external-name": "u-owner"},
		},
	}
	if _, err := ext.Delete(ctx, cr); err == nil || !strings.Contains(err.Error(), "does not allow deleting the owner") {
		t.Fatalf("Delete() error = %v, want owner error", err)
	}
	if !reflect.DeepEqual(fakeClient.deleteCalls, []string{"u-owner"}) {
		t.Errorf("delete calls = %v", fakeClient.deleteCalls)
	}

	fakeClient.deleteErr = nil
	noName := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: "fresh"}}
	if _, err := ext.Delete(ctx, noName); err != nil {
		t.Fatalf("Delete(no external-name) error: %v", err)
	}
	if len(fakeClient.deleteCalls) != 1 {
		t.Errorf("Delete(no external-name) called HA: %v", fakeClient.deleteCalls)
	}
}
