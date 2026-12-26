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

package longlivedtoken

import (
	"context"
	"fmt"
	"strings"
	"time"

	xpv1 "github.com/crossplane/crossplane-runtime/v2/apis/common/v1"
	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"
	"github.com/crossplane/crossplane-runtime/v2/pkg/event"
	"github.com/crossplane/crossplane-runtime/v2/pkg/feature"
	"github.com/crossplane/crossplane-runtime/v2/pkg/logging"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/ratelimiter"
	"github.com/crossplane/crossplane-runtime/v2/pkg/reconciler/managed"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/statemetrics"
	"github.com/pkg/errors"
	corev1 "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/holybitsllc/provider-homeassistant/apis/v1alpha1"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/providerconfig"
	"github.com/holybitsllc/provider-homeassistant/internal/ha"
)

const (
	errNotLongLivedToken   = "managed resource is not a LongLivedToken custom resource"
	errTrackPCUsage        = "cannot track ProviderConfig usage"
	errNewClient           = "cannot create Home Assistant client"
	errNoProviderConfigRef = "providerConfigRef is required"
	errWriteSecretRef      = "spec.writeConnectionSecretToRef.name is required"

	defaultClientName   = "Crossplane"
	defaultLifespanDays = 365
)

// SetupGated registers the LongLivedToken controller with safe-start gating.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	o.Gate.Register(func() {
		if err := Setup(mgr, o); err != nil {
			panic(errors.Wrap(err, "cannot setup LongLivedToken controller"))
		}
	}, v1alpha1.LongLivedTokenGroupVersionKind)
	return nil
}

// Setup wires the LongLivedToken controller into the manager. Connection
// details returned by the external client are published to the local
// connection Secret by crossplane-runtime's default local connection
// publisher (NewAPILocalSecretPublisher), wired by managed.NewReconciler.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	name := managed.ControllerName(v1alpha1.LongLivedTokenGroupKind)

	opts := []managed.ReconcilerOption{
		managed.WithExternalConnector(&connector{
			kube:   mgr.GetClient(),
			usage:  resource.NewProviderConfigUsageTracker(mgr.GetClient(), &v1alpha1.ProviderConfigUsage{}),
			logger: o.Logger.WithValues("controller", name),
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
			mgr.GetClient(), o.Logger, o.MetricOptions.MRStateMetrics, &v1alpha1.LongLivedTokenList{}, o.MetricOptions.PollStateMetricInterval,
		)
		if err := mgr.Add(stateMetricsRecorder); err != nil {
			return errors.Wrap(err, "cannot register MR state metrics recorder for LongLivedToken")
		}
	}

	r := managed.NewReconciler(mgr, resource.ManagedKind(v1alpha1.LongLivedTokenGroupVersionKind), opts...)

	return ctrl.NewControllerManagedBy(mgr).
		Named(name).
		WithOptions(o.ForControllerRuntime()).
		WithEventFilter(resource.DesiredStateChanged()).
		For(&v1alpha1.LongLivedToken{}).
		Complete(ratelimiter.NewReconciler(name, r, o.GlobalRateLimiter))
}

// LongLivedToken implements resource.LocalConnectionSecretOwner; the default
// crossplane-runtime v2 reconciler local connection publisher
// (managed.NewAPILocalSecretPublisher) publishes its connection details.
var _ resource.LocalConnectionSecretOwner = &v1alpha1.LongLivedToken{}

type connector struct {
	kube   client.Client
	usage  *resource.ProviderConfigUsageTracker
	logger logging.Logger
}

func (c *connector) Connect(ctx context.Context, mg resource.Managed) (managed.ExternalClient, error) {
	cr, ok := mg.(*v1alpha1.LongLivedToken)
	if !ok {
		return nil, errors.New(errNotLongLivedToken)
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
	logger := c.logger
	if logger == nil {
		logger = logging.NewNopLogger()
	}
	return &external{client: cl, kube: c.kube, namespace: cr.GetNamespace(), logger: logger}, nil
}

// LongLivedTokenClient is the subset of the Home Assistant client used by
// this controller. *ha.Client satisfies it.
type LongLivedTokenClient interface {
	PasswordLogin(ctx context.Context, username, password string) (*ha.AuthSession, error)
	CreateLongLivedAccessToken(ctx context.Context, accessToken string, lifespanDays int, clientName string) (string, error)
	ListRefreshTokens(ctx context.Context, accessToken string) ([]ha.RefreshToken, error)
	DeleteRefreshToken(ctx context.Context, accessToken, refreshTokenID string) error
	RevokeSession(ctx context.Context, refreshToken string) error
}

type external struct {
	client    LongLivedTokenClient
	kube      client.Client
	namespace string
	logger    logging.Logger
}

func (e *external) log() logging.Logger {
	if e.logger == nil {
		return logging.NewNopLogger()
	}
	return e.logger
}

func desiredClientName(cr *v1alpha1.LongLivedToken) string {
	if strings.TrimSpace(cr.Spec.ForProvider.ClientName) == "" {
		return defaultClientName
	}
	return cr.Spec.ForProvider.ClientName
}

func desiredLifespanDays(cr *v1alpha1.LongLivedToken) int {
	if cr.Spec.ForProvider.LifespanDays <= 0 {
		return defaultLifespanDays
	}
	return cr.Spec.ForProvider.LifespanDays
}

func passwordSecretIdentity(ref v1alpha1.SecretKeySelector, mrNamespace string) string {
	ns := ref.Namespace
	if ns == "" {
		ns = mrNamespace
	}
	return fmt.Sprintf("%s/%s#%s", ns, ref.Name, ref.Key)
}

func connectionSecretName(cr *v1alpha1.LongLivedToken) (string, error) {
	ref := cr.GetWriteConnectionSecretToReference()
	if ref == nil || strings.TrimSpace(ref.Name) == "" {
		return "", errors.New(errWriteSecretRef)
	}
	return ref.Name, nil
}

func connectionDetails(token, username, clientName string) managed.ConnectionDetails {
	return managed.ConnectionDetails{
		"token":       []byte(token),
		"username":    []byte(username),
		"client_name": []byte(clientName),
	}
}

// preserveDetails builds ConnectionDetails from an existing connection
// Secret so the publisher treats it as unchanged while drift is resolved.
func preserveDetails(token string, data map[string][]byte) managed.ConnectionDetails {
	d := managed.ConnectionDetails{"token": []byte(token)}
	if v, ok := data["username"]; ok {
		d["username"] = append([]byte(nil), v...)
	}
	if v, ok := data["client_name"]; ok {
		d["client_name"] = append([]byte(nil), v...)
	}
	return d
}

func (e *external) readConnectionToken(ctx context.Context, cr *v1alpha1.LongLivedToken) (string, map[string][]byte, bool, error) {
	name, err := connectionSecretName(cr)
	if err != nil {
		return "", nil, false, err
	}
	secret := &corev1.Secret{}
	if err := e.kube.Get(ctx, types.NamespacedName{Name: name, Namespace: e.namespace}, secret); err != nil {
		if kerrors.IsNotFound(err) {
			return "", nil, false, nil
		}
		return "", nil, false, errors.Wrap(err, "cannot get connection secret")
	}
	token := string(secret.Data["token"])
	if strings.TrimSpace(token) == "" {
		return "", secret.Data, false, nil
	}
	return token, secret.Data, true, nil
}

func (e *external) readPassword(ctx context.Context, cr *v1alpha1.LongLivedToken) (string, string, error) {
	data, rv, err := providerconfig.ReadSecretKey(ctx, e.kube, e.namespace, &cr.Spec.ForProvider.PasswordSecretRef)
	if err != nil {
		return "", "", errors.Wrap(err, "cannot read passwordSecretRef")
	}
	password := string(data)
	if strings.TrimSpace(password) == "" {
		return "", "", errors.New("passwordSecretRef references an empty password")
	}
	return password, rv, nil
}

func (e *external) passwordSecretRV(ctx context.Context, cr *v1alpha1.LongLivedToken) (string, error) {
	return providerconfig.SecretResourceVersion(ctx, e.kube, e.namespace, &cr.Spec.ForProvider.PasswordSecretRef)
}

// findIssuedRefreshTokenID identifies the refresh token created by the most
// recent mint. When the pre-mint listing succeeded, only a token ID that was
// not present before is accepted; otherwise the newest matching long-lived
// token is used.
func findIssuedRefreshTokenID(before, after []ha.RefreshToken, clientName string, beforeOK bool) string {
	beforeIDs := make(map[string]bool, len(before))
	if beforeOK {
		for _, t := range before {
			beforeIDs[t.ID] = true
		}
	}
	var best, bestNew *ha.RefreshToken
	for i := range after {
		t := &after[i]
		if t.Type != ha.TokenTypeLongLivedAccessToken || t.ClientName != clientName {
			continue
		}
		if best == nil || t.CreatedAt.After(best.CreatedAt) {
			best = t
		}
		if !beforeIDs[t.ID] && (bestNew == nil || t.CreatedAt.After(bestNew.CreatedAt)) {
			bestNew = t
		}
	}
	if bestNew != nil {
		return bestNew.ID
	}
	if beforeOK {
		return ""
	}
	if best != nil {
		return best.ID
	}
	return ""
}

func (e *external) mint(ctx context.Context, username, password string, lifespanDays int, clientName, oldRefreshID string) (token, refreshID string, err error) {
	sess, err := e.client.PasswordLogin(ctx, username, password)
	if err != nil {
		return "", "", errors.Wrap(err, "cannot log in to Home Assistant as target user")
	}
	if sess == nil || sess.AccessToken == "" {
		return "", "", errors.New("cannot log in to Home Assistant as target user: empty access token")
	}
	if sess.RefreshToken != "" {
		defer func() {
			if rerr := e.client.RevokeSession(context.WithoutCancel(ctx), sess.RefreshToken); rerr != nil {
				e.log().Debug("cannot revoke temporary Home Assistant login session", "error", rerr)
			}
		}()
	}

	before, beforeErr := e.client.ListRefreshTokens(ctx, sess.AccessToken)
	token, err = e.client.CreateLongLivedAccessToken(ctx, sess.AccessToken, lifespanDays, clientName)
	if err != nil {
		return "", "", err
	}
	after, afterErr := e.client.ListRefreshTokens(ctx, sess.AccessToken)
	if afterErr == nil {
		refreshID = findIssuedRefreshTokenID(before, after, clientName, beforeErr == nil)
	}
	if oldRefreshID != "" && oldRefreshID != refreshID {
		if derr := e.client.DeleteRefreshToken(ctx, sess.AccessToken, oldRefreshID); derr != nil {
			e.log().Info("cannot revoke previous long-lived access token during rotation", "refreshTokenId", oldRefreshID, "error", derr)
		}
	}
	return token, refreshID, nil
}

func (e *external) Observe(ctx context.Context, mg resource.Managed) (managed.ExternalObservation, error) {
	cr, ok := mg.(*v1alpha1.LongLivedToken)
	if !ok {
		return managed.ExternalObservation{}, errors.New(errNotLongLivedToken)
	}
	if strings.TrimSpace(cr.Spec.ForProvider.Username) == "" {
		return managed.ExternalObservation{}, errors.New("spec.forProvider.username is required")
	}
	secretName, err := connectionSecretName(cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	if meta.GetExternalName(cr) == "" {
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	token, data, found, err := e.readConnectionToken(ctx, cr)
	if err != nil {
		return managed.ExternalObservation{}, err
	}
	status := &cr.Status.AtProvider
	username := cr.Spec.ForProvider.Username
	clientName := desiredClientName(cr)
	lifespan := desiredLifespanDays(cr)
	identity := passwordSecretIdentity(cr.Spec.ForProvider.PasswordSecretRef, e.namespace)

	if !found {
		if status.Username != "" {
			// The token was previously issued but the connection Secret is
			// missing or empty. Keep the resource as existing and let Update
			// mint and publish a fresh token.
			status.SecretName = secretName
			cr.Status.SetConditions(xpv1.Available())
			return managed.ExternalObservation{ResourceExists: true, ResourceUpToDate: false}, nil
		}
		return managed.ExternalObservation{ResourceExists: false}, nil
	}

	rv, rvErr := e.passwordSecretRV(ctx, cr)
	drift := false

	if status.Username == "" {
		// First observation with an existing token Secret (for example after
		// status was lost): establish the baseline identity from the spec.
		status.Username = username
		status.ClientName = clientName
		status.LifespanDays = lifespan
		status.SecretName = secretName
		if status.IssuedTime == "" {
			status.IssuedTime = time.Now().UTC().Format(time.RFC3339)
		}
		if rvErr == nil {
			status.PasswordSecretRef = identity
			status.PasswordSecretResourceVersion = rv
		}
		if rvErr != nil {
			drift = true
		}
	} else {
		if status.Username != username || status.ClientName != clientName || status.LifespanDays != lifespan {
			drift = true
		}
		if status.SecretName != "" && status.SecretName != secretName {
			drift = true
		}
		if status.PasswordSecretRef != "" && status.PasswordSecretRef != identity {
			drift = true
		}
		switch {
		case rvErr != nil:
			drift = true
		case status.PasswordSecretResourceVersion == "":
			status.PasswordSecretRef = identity
			status.PasswordSecretResourceVersion = rv
		case status.PasswordSecretResourceVersion != rv:
			drift = true
		}
		if status.SecretName == "" {
			status.SecretName = secretName
		}
	}

	// Non-secret identity keys in the connection Secret should describe the
	// desired token identity; a mismatch usually means the Secret was
	// tampered with or belongs to an older spec.
	if su := string(data["username"]); su != "" && su != username {
		drift = true
	}
	if sc := string(data["client_name"]); sc != "" && sc != clientName {
		drift = true
	}

	cr.Status.SetConditions(xpv1.Available())
	obs := managed.ExternalObservation{
		ResourceExists:   true,
		ResourceUpToDate: !drift,
	}
	if drift {
		// Preserve the existing Secret contents exactly while Update runs.
		obs.ConnectionDetails = preserveDetails(token, data)
	} else {
		obs.ConnectionDetails = connectionDetails(token, status.Username, status.ClientName)
	}
	return obs, nil
}

func (e *external) Create(ctx context.Context, mg resource.Managed) (managed.ExternalCreation, error) {
	cr, ok := mg.(*v1alpha1.LongLivedToken)
	if !ok {
		return managed.ExternalCreation{}, errors.New(errNotLongLivedToken)
	}
	cr.Status.SetConditions(xpv1.Creating())
	secretName, err := connectionSecretName(cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	username := cr.Spec.ForProvider.Username
	if strings.TrimSpace(username) == "" {
		return managed.ExternalCreation{}, errors.New("spec.forProvider.username is required")
	}
	clientName := desiredClientName(cr)
	lifespan := desiredLifespanDays(cr)

	password, rv, err := e.readPassword(ctx, cr)
	if err != nil {
		return managed.ExternalCreation{}, err
	}
	token, refreshID, err := e.mint(ctx, username, password, lifespan, clientName, "")
	if err != nil {
		return managed.ExternalCreation{}, errors.Wrap(err, "cannot mint long-lived access token")
	}

	if meta.GetExternalName(cr) == "" {
		meta.SetExternalName(cr, cr.GetName())
	}
	cr.Status.AtProvider = v1alpha1.LongLivedTokenObservation{
		Username:                      username,
		ClientName:                    clientName,
		LifespanDays:                  lifespan,
		SecretName:                    secretName,
		IssuedTime:                    time.Now().UTC().Format(time.RFC3339),
		RefreshTokenID:                refreshID,
		PasswordSecretRef:             passwordSecretIdentity(cr.Spec.ForProvider.PasswordSecretRef, e.namespace),
		PasswordSecretResourceVersion: rv,
	}
	return managed.ExternalCreation{ConnectionDetails: connectionDetails(token, username, clientName)}, nil
}

func (e *external) Update(ctx context.Context, mg resource.Managed) (managed.ExternalUpdate, error) {
	cr, ok := mg.(*v1alpha1.LongLivedToken)
	if !ok {
		return managed.ExternalUpdate{}, errors.New(errNotLongLivedToken)
	}
	if meta.GetExternalName(cr) == "" {
		return managed.ExternalUpdate{}, errors.New("LongLivedToken has no external-name")
	}
	secretName, err := connectionSecretName(cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	username := cr.Spec.ForProvider.Username
	if strings.TrimSpace(username) == "" {
		return managed.ExternalUpdate{}, errors.New("spec.forProvider.username is required")
	}
	clientName := desiredClientName(cr)
	lifespan := desiredLifespanDays(cr)

	password, rv, err := e.readPassword(ctx, cr)
	if err != nil {
		return managed.ExternalUpdate{}, err
	}
	oldRefreshID := cr.Status.AtProvider.RefreshTokenID
	token, refreshID, err := e.mint(ctx, username, password, lifespan, clientName, oldRefreshID)
	if err != nil {
		return managed.ExternalUpdate{}, errors.Wrap(err, "cannot mint long-lived access token")
	}

	cr.Status.AtProvider = v1alpha1.LongLivedTokenObservation{
		Username:                      username,
		ClientName:                    clientName,
		LifespanDays:                  lifespan,
		SecretName:                    secretName,
		IssuedTime:                    time.Now().UTC().Format(time.RFC3339),
		RefreshTokenID:                refreshID,
		PasswordSecretRef:             passwordSecretIdentity(cr.Spec.ForProvider.PasswordSecretRef, e.namespace),
		PasswordSecretResourceVersion: rv,
	}
	return managed.ExternalUpdate{ConnectionDetails: connectionDetails(token, username, clientName)}, nil
}

func (e *external) Delete(ctx context.Context, mg resource.Managed) (managed.ExternalDelete, error) {
	cr, ok := mg.(*v1alpha1.LongLivedToken)
	if !ok {
		return managed.ExternalDelete{}, errors.New(errNotLongLivedToken)
	}
	cr.Status.SetConditions(xpv1.Deleting())
	if meta.GetExternalName(cr) == "" {
		return managed.ExternalDelete{}, nil
	}

	// Best-effort revocation: credentials may have been removed or rotated.
	// Deletion must never be blocked indefinitely by revocation failures.
	password, _, err := e.readPassword(ctx, cr)
	if err != nil {
		e.log().Info("skipping long-lived access token revocation; password credentials unavailable", "error", err)
		return managed.ExternalDelete{}, nil
	}
	sess, err := e.client.PasswordLogin(ctx, cr.Spec.ForProvider.Username, password)
	if err != nil {
		e.log().Info("skipping long-lived access token revocation; password login failed", "error", err)
		return managed.ExternalDelete{}, nil
	}
	if sess == nil || sess.AccessToken == "" {
		e.log().Info("skipping long-lived access token revocation; password login returned no access token")
		return managed.ExternalDelete{}, nil
	}
	if sess.RefreshToken != "" {
		defer func() {
			if rerr := e.client.RevokeSession(context.WithoutCancel(ctx), sess.RefreshToken); rerr != nil {
				e.log().Debug("cannot revoke temporary Home Assistant login session", "error", rerr)
			}
		}()
	}

	tokens, err := e.client.ListRefreshTokens(ctx, sess.AccessToken)
	if err != nil {
		e.log().Info("skipping long-lived access token revocation; cannot list refresh tokens", "error", err)
		return managed.ExternalDelete{}, nil
	}

	clientName := desiredClientName(cr)
	targetID := ""
	if want := cr.Status.AtProvider.RefreshTokenID; want != "" {
		for _, t := range tokens {
			if t.ID == want {
				targetID = want
				break
			}
		}
	}
	if targetID == "" {
		var newest *ha.RefreshToken
		for i := range tokens {
			t := &tokens[i]
			if t.Type != ha.TokenTypeLongLivedAccessToken || t.ClientName != clientName {
				continue
			}
			if newest == nil || t.CreatedAt.After(newest.CreatedAt) {
				newest = t
			}
		}
		if newest != nil {
			targetID = newest.ID
		}
	}
	if targetID == "" {
		e.log().Info("no matching long-lived access token found to revoke")
		return managed.ExternalDelete{}, nil
	}
	if err := e.client.DeleteRefreshToken(ctx, sess.AccessToken, targetID); err != nil {
		e.log().Info("best-effort long-lived access token revocation failed; continuing deletion", "refreshTokenId", targetID, "error", err)
	}
	return managed.ExternalDelete{}, nil
}

func (e *external) Disconnect(_ context.Context) error { return nil }
