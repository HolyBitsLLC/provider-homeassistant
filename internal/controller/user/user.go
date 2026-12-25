/*
Copyright 2025 The HolyBitsLLC Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package user

import (
	"context"
	"slices"
	"strings"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/ratelimiter"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/statemetrics"
	"github.com/pkg/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/providerconfig"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

const (
	errNotUser             = "managed resource is not a User custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
)

// SetupGated registers the User controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup User controller"))
		}
	}, v1alpha1.UserGroupVersionKind)
	return nil
}

// Setup wires the User controller into the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.UserGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:  mgr.GetClient(),
			usage: resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
		}),
		managed.WithLogger(o.Logger.WithValues("controller", name)),
		managed.WithPollInterval(o.PollInterval),
		managed.WithRecorder(event.NewAPIRecorder(mgr.GetEventRecorderFor(name))),
	}

	if o.Features.Enabled(feature.EnableBetaManagementPolicies) {
		opts = append(opts, managed.WithManagementPolicies())
	}
	if o.Features.Enabled(feature.EnableAlphaChangeLogs) {
		opts = append(opts, managed.WithChangeLogger(o.ChangeLogOptions.ChangeLogger))
	}
	if o.MetricOptions != nil {
		opts = append(opts, managed.WithMetricRecorder(o.MetricOptions.MRMetrics))
	}
	if o.MetricOptions != nil && o.MetricOptions.MRStateMetrics != nil {
		stateMetricsRecorder := statemetrics.NewMRStateRecorder(
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.UserList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for User")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.UserGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.User{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

type connector struct {
	kube  client.Client
	usage *resource.ProviderConfigUsageTracker
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.User)
	if !ok {
		return nil, errors.New(errNotUser)
	}
	if err := c.usage.Track(ctx, cr); err != nil {
		return nil, errors.Wrap(err, errTrackPCUsage)
	}
	ref := cr.GetProviderConfigReference()
	if ref == nil {
		return nil, errors.New(errNoProviderConfigRef)
	}
	cl, err := providerconfig.NewClient(ctx, c.kube, ref, cr.GetNamespace())
	if err != nil {
		return nil, errors.Wrap(err, errNewClient)
	}
	return &external{client: cl, kube: c.kube, namespace: cr.GetNamespace()}, nil
}

// UserClient is the subset of the Home Assistant client used by this
// controller. *ha.Client satisfies it.
type UserClient interface {
	ListUsers(ctx context.Context) ([]ha.HAUser, error)
	CreateUser(ctx context.Context, name string, groupIDs []string, localOnly bool) (*ha.HAUser, error)
	UpdateUser(ctx context.Context, userID string, p ha.UserUpdateParams) (*ha.HAUser, error)
	DeleteUser(ctx context.Context, userID string) error
	CreateHomeAssistantCredential(ctx context.Context, userID, username, password string) error
	ChangeHomeAssistantUsername(ctx context.Context, userID, username string) error
	ChangeHomeAssistantPassword(ctx context.Context, userID, password string) error
}

type external struct {
	client    UserClient
	kube      client.Client
	namespace string
}

// GroupID maps the API group name to Home Assistant's system group ID.
func GroupID(group string) (string, error) {
	switch group {
	case "", "user":
		return ha.GroupIDUser, nil
	case "admin":
		return ha.GroupIDAdmin, nil
	case "read-only":
		return ha.GroupIDReadOnly, nil
	default:
		return "", errors.Errorf("unsupported group %q; supported groups are admin, user, read-only", group)
	}
}

// GroupName maps Home Assistant group IDs to the API group name.
func GroupName(groupIDs []string) string {
	switch {
	case slices.Contains(groupIDs, ha.GroupIDAdmin):
		return "admin"
	case slices.Contains(groupIDs, ha.GroupIDReadOnly):
		return "read-only"
	case slices.Contains(groupIDs, ha.GroupIDUser):
		return "user"
	default:
		return ""
	}
}

func desiredGroup(cr *v1alpha1.User) string {
	if cr.Spec.ForProvider.Group == "" {
		return "user"
	}
	return cr.Spec.ForProvider.Group
}

func desiredLocalOnly(cr *v1alpha1.User) bool {
	return cr.Spec.ForProvider.LocalOnly != nil && *cr.Spec.ForProvider.LocalOnly
}

func desiredIsActive(cr *v1alpha1.User) bool {
	if cr.Spec.ForProvider.IsActive == nil {
		return true
	}
	return *cr.Spec.ForProvider.IsActive
}

func observedUsername(u ha.HAUser) string {
	if u.Username == nil {
		return ""
	}
	return *u.Username
}

func fillObservation(cr *v1alpha1.User, u ha.HAUser, passwordRV string) {
	cr.Status.AtProvider.UserID = u.ID
	cr.Status.AtProvider.Username = observedUsername(u)
	cr.Status.AtProvider.Group = GroupName(u.GroupIDs)
	cr.Status.AtProvider.IsAdmin = slices.Contains(u.GroupIDs, ha.GroupIDAdmin)
	cr.Status.AtProvider.IsOwner = u.IsOwner
	cr.Status.AtProvider.IsActive = u.IsActive
	cr.Status.AtProvider.LocalOnly = u.LocalOnly
	cr.Status.AtProvider.HasCredentials = len(u.Credentials) > 0
	cr.Status.AtProvider.HasPasswordLogin = u.HasPasswordLogin()
	cr.Status.AtProvider.PasswordSecretResourceVersion = passwordRV
}

func (e *external) secretResourceVersion(ctx context.Context, cr *v1alpha1.User) (string, error) {
	ref := cr.Spec.ForProvider.PasswordSecretRef
	if ref == nil {
		return "", nil
	}
	rv, err := providerconfig.SecretResourceVersion(ctx, e.kube, e.namespace, ref)
	if err != nil {
		return "", errors.Wrap(err, "cannot read passwordSecretRef")
	}
	return rv, nil
}

func (e *external) readPassword(ctx context.Context, cr *v1alpha1.User) (string, string, error) {
	ref := cr.Spec.ForProvider.PasswordSecretRef
	if ref == nil {
		return "", "", errors.New("spec.forProvider.passwordSecretRef is required to set a password login")
	}
	data, rv, err := providerconfig.ReadSecretKey(ctx, e.kube, e.namespace, ref)
	if err != nil {
		return "", "", errors.Wrap(err, "cannot read passwordSecretRef")
	}
	password := string(data)
	if strings.TrimSpace(password) == "" {
		return "", "", errors.New("passwordSecretRef references an empty password")
	}
	return password, rv, nil
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.User)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotUser)
	}
	desiredGroupID, err := GroupID(desiredGroup(cr))
	if err != nil {
		return managed.ExternalObservation{}, err
	}

	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	currentRV, err := e.secretResourceVersion(ctx, cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}

	users, err := e.client.ListUsers(ctx)
	if err != nil {
		return managed.ExternalObservation{}, errors.Wrap(err, "cannot observe Home Assistant user")
	}
	var found *ha.HAUser
	for i := range users {
		if users[i].ID == extName {
			found = &users[i]
			break
		}
	}
	if found == nil {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	// Baseline or detect password Secret rotations without reading/storing the
	// password in status.
	previousRV := cr.Status.AtProvider.PasswordSecretResourceVersion
	nextRV := currentRV
	passwordRotated := false
	if cr.Spec.ForProvider.PasswordSecretRef != nil {
		if previousRV == "" {
			// Adoption or first observation: accept the existing credential as-is
			// and record the current Secret version as baseline.
			nextRV = currentRV
		} else if previousRV != currentRV {
			nextRV = previousRV
			passwordRotated = true
		}
	} else {
		nextRV = ""
	}

	fillObservation(cr, *found, nextRV)

	drift := false
	if found.Name != cr.Spec.ForProvider.Name {
		drift = true
	}
	if len(found.GroupIDs) != 1 || found.GroupIDs[0] != desiredGroupID {
		drift = true
	}
	if found.LocalOnly != desiredLocalOnly(cr) {
		drift = true
	}
	if found.IsActive != desiredIsActive(cr) {
		drift = true
	}
	if cr.Spec.ForProvider.Username != nil && observedUsername(*found) != *cr.Spec.ForProvider.Username {
		drift = true
	}
	if passwordRotated {
		drift = true
	}

	cr.Status.SetConditions(xpv1.Available())
	return managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !drift,
	}, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.User)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotUser)
	}
	groupID, err := GroupID(desiredGroup(cr))
	if err != nil {
		return managed.ExternalCreation{}, err
	}

	// Validate and read the password before creating the HA user so a missing
	// Secret cannot leave a user without its requested login behind.
	var (
		password   string
		passwordRV string
	)
	if cr.Spec.ForProvider.Username != nil {
		if cr.Spec.ForProvider.PasswordSecretRef == nil {
			return managed.ExternalCreation{}, errors.Errorf("spec.forProvider.passwordSecretRef is required to create the Home Assistant login %q for a new user", *cr.Spec.ForProvider.Username)
		}
		password, passwordRV, err = e.readPassword(ctx, cr)
		if err != nil {
			return managed.ExternalCreation{}, err
		}
	}

	cr.Status.SetConditions(xpv1.Creating())
	u, err := e.client.CreateUser(ctx, cr.Spec.ForProvider.Name, []string{groupID}, desiredLocalOnly(cr))
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot create Home Assistant user")
	}
	if u.ID == "" {
		return managed.ExternalCreation{}, errors.New("cannot create Home Assistant user: Home Assistant returned no user id")
	}
	// Persist external-name immediately so a later credential failure cannot
	// create a duplicate user on retry.
	meta.SetExternalName(cr, u.ID)

	if cr.Spec.ForProvider.Username != nil {
		if err := e.client.CreateHomeAssistantCredential(ctx, u.ID, *cr.Spec.ForProvider.Username, password); err != nil {
			return managed.ExternalCreation{}, errors.Wrap(err, "cannot create Home Assistant password login")
		}
		u.Username = cr.Spec.ForProvider.Username
		u.Credentials = append(u.Credentials, ha.Credential{Type: "homeassistant"})
		// Best effort refresh so status reflects what HA stored.
		if users, err := e.client.ListUsers(ctx); err == nil {
			for i := range users {
				if users[i].ID == u.ID {
					u = &users[i]
					break
				}
			}
		}
	}

	fillObservation(cr, *u, passwordRV)
	cr.Status.AtProvider.UserID = u.ID
	if cr.Spec.ForProvider.Username != nil {
		cr.Status.AtProvider.Username = *cr.Spec.ForProvider.Username
		cr.Status.AtProvider.HasPasswordLogin = true
		cr.Status.AtProvider.HasCredentials = true
	}
	return managed.ExternalCreation{}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.User)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotUser)
	}
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalUpdate{}, errors.New("User has no external-name")
	}
	groupID, err := GroupID(desiredGroup(cr))
	if err != nil {
		return managed.ExternalUpdate{}, err
	}

	updated, err := e.client.UpdateUser(ctx, extName, ha.UserUpdateParams{
		Name:      cr.Spec.ForProvider.Name,
		IsActive:  desiredIsActive(cr),
		GroupIDs:  []string{groupID},
		LocalOnly: desiredLocalOnly(cr),
	})
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot update Home Assistant user")
	}
	if updated == nil || updated.ID == "" {
		updated = &ha.HAUser{ID: extName}
	}
	updated.ID = extName

	appliedRV := cr.Status.AtProvider.PasswordSecretResourceVersion
	if ref := cr.Spec.ForProvider.PasswordSecretRef; ref == nil {
		appliedRV = ""
	}

	if cr.Spec.ForProvider.Username != nil {
		desiredUsername := *cr.Spec.ForProvider.Username
		currentUsername := observedUsername(*updated)
		hasLogin := updated.HasPasswordLogin()

		switch {
		case currentUsername == desiredUsername && hasLogin:
			// Credential exists with the right username. Only change the
			// password when the referenced Secret's resourceVersion changed
			// after the baseline was recorded.
			if cr.Spec.ForProvider.PasswordSecretRef != nil {
				rv, err := e.secretResourceVersion(ctx, cr)
				if err != nil {
					return managed.ExternalUpdate{}, err
				}
				if cr.Status.AtProvider.PasswordSecretResourceVersion != "" && cr.Status.AtProvider.PasswordSecretResourceVersion != rv {
					password, actualRV, err := e.readPassword(ctx, cr)
					if err != nil {
						return managed.ExternalUpdate{}, err
					}
					if err := e.client.ChangeHomeAssistantPassword(ctx, extName, password); err != nil {
						return managed.ExternalUpdate{}, errors.Wrap(err, "cannot change Home Assistant password (owner token required)")
					}
					appliedRV = actualRV
				} else if cr.Status.AtProvider.PasswordSecretResourceVersion == "" {
					appliedRV = rv
				}
			}

		case hasLogin && currentUsername != desiredUsername:
			// Rename the existing homeassistant login. HA requires the owner's
			// token for this command.
			if err := e.client.ChangeHomeAssistantUsername(ctx, extName, desiredUsername); err != nil {
				return managed.ExternalUpdate{}, errors.Wrap(err, "cannot change Home Assistant username (owner token required)")
			}
			if cr.Spec.ForProvider.PasswordSecretRef != nil {
				password, rv, err := e.readPassword(ctx, cr)
				if err != nil {
					return managed.ExternalUpdate{}, err
				}
				if err := e.client.ChangeHomeAssistantPassword(ctx, extName, password); err != nil {
					return managed.ExternalUpdate{}, errors.Wrap(err, "cannot change Home Assistant password (owner token required)")
				}
				appliedRV = rv
			}

		default:
			// No password login yet (or username missing): create one.
			password, rv, err := e.readPassword(ctx, cr)
			if err != nil {
				return managed.ExternalUpdate{}, err
			}
			if err := e.client.CreateHomeAssistantCredential(ctx, extName, desiredUsername, password); err != nil {
				return managed.ExternalUpdate{}, errors.Wrap(err, "cannot create Home Assistant password login")
			}
			updated.Username = &desiredUsername
			updated.Credentials = append(updated.Credentials, ha.Credential{Type: "homeassistant"})
			appliedRV = rv
		}
	}

	fillObservation(cr, *updated, appliedRV)
	cr.Status.AtProvider.UserID = extName
	if cr.Spec.ForProvider.Username != nil {
		cr.Status.AtProvider.Username = *cr.Spec.ForProvider.Username
		cr.Status.AtProvider.HasPasswordLogin = true
		cr.Status.AtProvider.HasCredentials = true
	}
	return managed.ExternalUpdate{}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.User)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotUser)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	extName := meta.GetExternalName(cr)
	if extName == "" {
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteUser(ctx, extName); err != nil {
		return managed.ExternalDelete{}, err
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
