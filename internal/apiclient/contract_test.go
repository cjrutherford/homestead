package apiclient

// Contract test (S534): the client and the documented API agree.
//
// docs/PARITY.md is the route matrix. This test registers every documented
// route on a stub mux, calls every exported client method against it, and
// proves (a) each call lands on a documented "METHOD /path" pattern and
// (b) every documented route a CLI command claims is exercised by the
// client (or sits in an explicit exemption list with a reason).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"homestead/internal/backup"
	"homestead/internal/craftfiles"
	"homestead/internal/desired"
	"homestead/internal/docker"
	"homestead/internal/operation"
	"homestead/internal/sso"
)

type parityRow struct {
	Method, Path string
	CLI          []string
}

func (r parityRow) pattern() string { return r.Method + " " + r.Path }

// loadParity parses the PARITY.md table (| Method | Path | CLI | Dashboard | Notes |).
func loadParity(t *testing.T) []parityRow {
	t.Helper()
	raw, err := os.ReadFile("../../docs/PARITY.md")
	if err != nil {
		t.Fatalf("read PARITY.md: %v", err)
	}
	var rows []parityRow
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if cells[0] == "Method" || strings.Trim(cells[1], "-") == "" {
			continue
		}
		if len(cells) != 5 {
			t.Fatalf("malformed parity row: %s", line)
		}
		var cli []string
		for _, part := range strings.Split(cells[2], "`") {
			if p := strings.TrimSpace(part); p != "" && p != "," && p != "n/a" {
				cli = append(cli, p)
			}
		}
		rows = append(rows, parityRow{Method: cells[0], Path: cells[1], CLI: cli})
	}
	if len(rows) < 100 {
		t.Fatalf("parsed only %d parity rows", len(rows))
	}
	return rows
}

// contractStub is a stub daemon: every documented route answers with the
// per-call canned status/body; anything else is recorded as undocumented.
type contractStub struct {
	mu           sync.Mutex
	status       int
	body         string
	hit          map[string]bool
	undocumented []string
	calls        []string
}

func newContractStub(t *testing.T, rows []parityRow) (*contractStub, *Client) {
	t.Helper()
	stub := &contractStub{hit: map[string]bool{}}
	mux := http.NewServeMux()
	for _, row := range rows {
		// The dashboard catch-alls would swallow undocumented API routes.
		if row.Path == "/" {
			continue
		}
		mux.HandleFunc(row.pattern(), func(w http.ResponseWriter, r *http.Request) {
			stub.mu.Lock()
			stub.hit[r.Pattern] = true
			stub.calls = append(stub.calls, r.Pattern)
			status, body := stub.status, stub.body
			stub.mu.Unlock()
			if body != "" {
				w.Header().Set("Content-Type", "application/json")
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		})
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern == "" {
			stub.mu.Lock()
			stub.undocumented = append(stub.undocumented, r.Method+" "+r.URL.Path)
			stub.mu.Unlock()
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return stub, New(ts.URL, WithToken("contract-token"))
}

type contractCall struct {
	name   string
	status int    // stub status; default 200
	body   string // stub JSON body; default {}
	call   func(ctx context.Context, c *Client) error
}

func ok[T any](_ T, err error) error { return err }

func ok2[A, B any](_ A, _ B, err error) error { return err }

const (
	list = `[]`
	obj  = `{}`
)

// contractCalls lists every exported client method that issues a request.
func contractCalls() []contractCall {
	cfg := map[string]any{"hostname": "homestead"}
	body := map[string]any{"x": "y"}
	changes := []map[string]any{{"name": "a", "value": "b"}}
	sched := backup.Schedule{Package: "jellyfin"}
	return []contractCall{
		{name: "Healthz", call: func(ctx context.Context, c *Client) error { return ok(c.Healthz(ctx)) }},
		{name: "Version", call: func(ctx context.Context, c *Client) error { return ok(c.Version(ctx)) }},
		{name: "GetConfig", call: func(ctx context.Context, c *Client) error { return ok(c.GetConfig(ctx)) }},
		{name: "ExportConfig", call: func(ctx context.Context, c *Client) error { return ok(c.ExportConfig(ctx)) }},
		{name: "ImportConfig", call: func(ctx context.Context, c *Client) error {
			return ok(c.ImportConfig(ctx, desired.Export{}, map[string]string{"k": "v"}))
		}},
		{name: "PreviewImport", call: func(ctx context.Context, c *Client) error { return ok(c.PreviewImport(ctx, "text")) }},
		{name: "PlanConfig", call: func(ctx context.Context, c *Client) error { return ok(c.PlanConfig(ctx, cfg)) }},
		{name: "ApplyConfig", call: func(ctx context.Context, c *Client) error { return ok2(c.ApplyConfig(ctx, cfg)) }},
		{name: "MyApps", call: func(ctx context.Context, c *Client) error { return ok(c.MyApps(ctx)) }},
		{name: "PersonApps", call: func(ctx context.Context, c *Client) error { return ok(c.PersonApps(ctx, 7)) }},
		{name: "SetupAdmin", status: 201, call: func(ctx context.Context, c *Client) error { return ok(c.SetupAdmin(ctx, "owner", "pw")) }},
		{name: "SetupAdminSession", status: 201, call: func(ctx context.Context, c *Client) error {
			return ok2(c.SetupAdminSession(ctx, "owner", "pw"))
		}},
		{name: "Login", call: func(ctx context.Context, c *Client) error { return ok(c.Login(ctx, "owner", "pw")) }},
		{name: "Logout", status: 204, call: func(ctx context.Context, c *Client) error { return c.Logout(ctx, "tok") }},
		{name: "ChangePassword", call: func(ctx context.Context, c *Client) error { return c.ChangePassword(ctx, "tok", "old", "new") }},
		{name: "LockoutStatus", call: func(ctx context.Context, c *Client) error { return ok(c.LockoutStatus(ctx, "tok")) }},
		{name: "Identity", call: func(ctx context.Context, c *Client) error { return ok(c.Identity(ctx)) }},
		{name: "Claim", call: func(ctx context.Context, c *Client) error { return ok(c.Claim(ctx, "claim-token")) }},
		{name: "Recover", call: func(ctx context.Context, c *Client) error { return ok(c.Recover(ctx, "owner", "pw")) }},
		{name: "FirewallStatus", call: func(ctx context.Context, c *Client) error { return ok(c.FirewallStatus(ctx)) }},
		{name: "FirewallPlan", call: func(ctx context.Context, c *Client) error { return ok(c.FirewallPlan(ctx)) }},
		{name: "FirewallApply", call: func(ctx context.Context, c *Client) error { return c.FirewallApply(ctx) }},
		{name: "GetOperation", call: func(ctx context.Context, c *Client) error { return ok(c.GetOperation(ctx, 5)) }},
		{name: "ListOperations", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.ListOperations(ctx, 10)) }},
		{name: "StreamOperation", body: "data: {\"id\":5,\"status\":\"succeeded\"}\n\n", call: func(ctx context.Context, c *Client) error {
			var seen []operation.Operation
			err := c.StreamOperation(ctx, 5, func(op operation.Operation) { seen = append(seen, op) })
			if err == nil && len(seen) != 1 {
				return fmt.Errorf("stream delivered %d states, want 1", len(seen))
			}
			return err
		}},
		{name: "AuditList", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.AuditList(ctx, 20)) }},
		{name: "AuditVerify", call: func(ctx context.Context, c *Client) error { return ok(c.AuditVerify(ctx)) }},
		{name: "DockerHealth", call: func(ctx context.Context, c *Client) error { return ok(c.DockerHealth(ctx)) }},
		{name: "StorageMounts", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.StorageMounts(ctx)) }},
		{name: "StorageRegistrations", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.StorageRegistrations(ctx)) }},
		{name: "StorageRegister", call: func(ctx context.Context, c *Client) error {
			return ok(c.StorageRegister(ctx, "/mnt/data", "data", "owner"))
		}},
		{name: "StorageAssignments", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.StorageAssignments(ctx)) }},
		{name: "StorageAssign", call: func(ctx context.Context, c *Client) error {
			return ok(c.StorageAssign(ctx, "media", "/mnt/data", "owner", true))
		}},
		{name: "StorageUnassign", status: 204, call: func(ctx context.Context, c *Client) error { return c.StorageUnassign(ctx, "media") }},
		{name: "StorageUnregister", status: 204, call: func(ctx context.Context, c *Client) error { return c.StorageUnregister(ctx, "/mnt/data") }},
		{name: "Doctor", call: func(ctx context.Context, c *Client) error { return ok(c.Doctor(ctx)) }},
		{name: "DoctorLive", call: func(ctx context.Context, c *Client) error { return ok(c.DoctorLive(ctx)) }},
		{name: "CatalogBundles", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.CatalogBundles(ctx)) }},
		{name: "CatalogPackages", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.CatalogPackages(ctx)) }},
		{name: "CatalogPackage", call: func(ctx context.Context, c *Client) error { return ok(c.CatalogPackage(ctx, "jellyfin")) }},
		{name: "PlanInstall", call: func(ctx context.Context, c *Client) error { return ok(c.PlanInstall(ctx, "jellyfin", body)) }},
		{name: "PlanInstallAccess", call: func(ctx context.Context, c *Client) error { return ok(c.PlanInstallAccess(ctx, "jellyfin", body)) }},
		{name: "InstallPackage", call: func(ctx context.Context, c *Client) error { return ok(c.InstallPackage(ctx, "jellyfin", body)) }},
		{name: "InstallPackageWithAdmins", call: func(ctx context.Context, c *Client) error {
			return ok(c.InstallPackageWithAdmins(ctx, "jellyfin", body, "pw"))
		}},
		{name: "UninstallPackage", call: func(ctx context.Context, c *Client) error { return ok(c.UninstallPackage(ctx, "jellyfin", body)) }},
		{name: "ConfigurePackage", call: func(ctx context.Context, c *Client) error { return ok(c.ConfigurePackage(ctx, "jellyfin", changes)) }},
		{name: "ConfigurePackageRotating", call: func(ctx context.Context, c *Client) error {
			return ok(c.ConfigurePackageRotating(ctx, "jellyfin", changes, []string{"s"}))
		}},
		{name: "RevealAppSecret", call: func(ctx context.Context, c *Client) error { return ok(c.RevealAppSecret(ctx, "jellyfin", "admin")) }},
		{name: "AppSecrets", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.AppSecrets(ctx, "jellyfin")) }},
		{name: "RegisterAppSecret", call: func(ctx context.Context, c *Client) error {
			return ok(c.RegisterAppSecret(ctx, "jellyfin", "admin", "v", false, false))
		}},
		{name: "RotatePackageSecrets", call: func(ctx context.Context, c *Client) error {
			return ok(c.RotatePackageSecrets(ctx, "jellyfin", []string{"admin"}))
		}},
		{name: "AdoptPackageSecrets", call: func(ctx context.Context, c *Client) error { return ok(c.AdoptPackageSecrets(ctx, "jellyfin")) }},
		{name: "AppSignIn", call: func(ctx context.Context, c *Client) error { return ok(c.AppSignIn(ctx, "jellyfin")) }},
		{name: "AppSignInPlan", call: func(ctx context.Context, c *Client) error { return ok(c.AppSignInPlan(ctx, "jellyfin", true)) }},
		{name: "AppSignInApply", call: func(ctx context.Context, c *Client) error {
			return ok(c.AppSignInApply(ctx, "jellyfin", AppSignInRequest{}))
		}},
		{name: "AppSignInAccess", call: func(ctx context.Context, c *Client) error { return ok(c.AppSignInAccess(ctx, "jellyfin", "tok")) }},
		{name: "AppPublic", call: func(ctx context.Context, c *Client) error { return ok(c.AppPublic(ctx, "jellyfin")) }},
		{name: "AppPublicPlan", call: func(ctx context.Context, c *Client) error {
			return ok(c.AppPublicPlan(ctx, "jellyfin", AppPublicRequest{}))
		}},
		{name: "AppPublicApply", call: func(ctx context.Context, c *Client) error {
			return ok(c.AppPublicApply(ctx, "jellyfin", AppPublicRequest{}))
		}},
		{name: "AppReach", call: func(ctx context.Context, c *Client) error { return ok(c.AppReach(ctx, "jellyfin")) }},
		{name: "ReadLinks", call: func(ctx context.Context, c *Client) error { return ok(c.ReadLinks(ctx, "nextcloud")) }},
		{name: "ReadLinksPlan", call: func(ctx context.Context, c *Client) error {
			return ok(c.ReadLinksPlan(ctx, "nextcloud", ReadLinksRequest{}))
		}},
		{name: "ReadLinksApprove", call: func(ctx context.Context, c *Client) error {
			return ok(c.ReadLinksApprove(ctx, "nextcloud", ReadLinksRequest{}))
		}},
		{name: "AppSetupStatus", call: func(ctx context.Context, c *Client) error { return ok(c.AppSetupStatus(ctx, "jellyfin")) }},
		{name: "AppSetupResume", call: func(ctx context.Context, c *Client) error {
			return ok(c.AppSetupResume(ctx, "jellyfin", AppSetupResumeRequest{}))
		}},
		{name: "AppSetupResumeAdmin", call: func(ctx context.Context, c *Client) error {
			return ok(c.AppSetupResumeAdmin(ctx, "jellyfin", AppSetupResumeRequest{}, "pw"))
		}},
		{name: "AppSetupSkip", call: func(ctx context.Context, c *Client) error { return ok(c.AppSetupSkip(ctx, "jellyfin")) }},
		{name: "AppMove", call: func(ctx context.Context, c *Client) error { return ok(c.AppMove(ctx, "jellyfin")) }},
		{name: "AppMovePlan", call: func(ctx context.Context, c *Client) error { return ok(c.AppMovePlan(ctx, "jellyfin")) }},
		{name: "AppMoveApply", call: func(ctx context.Context, c *Client) error { return ok(c.AppMoveApply(ctx, "jellyfin", "digest")) }},
		{name: "EdgeDeploy", call: func(ctx context.Context, c *Client) error { return ok(c.EdgeDeploy(ctx)) }},
		{name: "EdgeRoutes", call: func(ctx context.Context, c *Client) error { return ok(c.EdgeRoutes(ctx)) }},
		{name: "EdgeReconcile", call: func(ctx context.Context, c *Client) error { return ok(c.EdgeReconcile(ctx, []docker.Route{{}})) }},
		{name: "ExposureReview", call: func(ctx context.Context, c *Client) error { return ok(c.ExposureReview(ctx)) }},
		{name: "ExposureApprovals", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.ExposureApprovals(ctx)) }},
		{name: "ExposureApprove", call: func(ctx context.Context, c *Client) error {
			return ok(c.ExposureApprove(ctx, "owner", []string{"lan"}))
		}},
		{name: "ExposureApply", call: func(ctx context.Context, c *Client) error { return ok(c.ExposureApply(ctx, "host.example")) }},
		{name: "TunnelStatus", call: func(ctx context.Context, c *Client) error { return ok(c.TunnelStatus(ctx)) }},
		{name: "TunnelPlan", call: func(ctx context.Context, c *Client) error { return ok(c.TunnelPlan(ctx, TunnelRequest{})) }},
		{name: "TunnelSetup", call: func(ctx context.Context, c *Client) error { return ok(c.TunnelSetup(ctx, TunnelRequest{}, "digest")) }},
		{name: "TunnelTeardown", call: func(ctx context.Context, c *Client) error { return ok(c.TunnelTeardown(ctx, "tunnel-1")) }},
		{name: "Names", call: func(ctx context.Context, c *Client) error { return ok(c.Names(ctx)) }},
		{name: "Monitoring", call: func(ctx context.Context, c *Client) error { return ok(c.Monitoring(ctx)) }},
		{name: "MonitoringPlan", call: func(ctx context.Context, c *Client) error { return ok(c.MonitoringPlan(ctx, true)) }},
		{name: "Alerts/mine", call: func(ctx context.Context, c *Client) error { return ok(c.Alerts(ctx, 0)) }},
		{name: "Alerts/person", call: func(ctx context.Context, c *Client) error { return ok(c.Alerts(ctx, 1)) }},
		{name: "TestAlerts", call: func(ctx context.Context, c *Client) error { return ok(c.TestAlerts(ctx)) }},
		{name: "AddAlertEmail", call: func(ctx context.Context, c *Client) error { return ok(c.AddAlertEmail(ctx, "")) }},
		{name: "AddAlertNtfy", call: func(ctx context.Context, c *Client) error { return ok(c.AddAlertNtfy(ctx)) }},
		{name: "Ntfy", call: func(ctx context.Context, c *Client) error { return ok(c.Ntfy(ctx)) }},
		{name: "SetNtfyIPhone", call: func(ctx context.Context, c *Client) error { return ok(c.SetNtfyIPhone(ctx, true)) }},
		{name: "MailServer", call: func(ctx context.Context, c *Client) error { return ok(c.MailServer(ctx)) }},
		{name: "SetMailServer", call: func(ctx context.Context, c *Client) error { return ok(c.SetMailServer(ctx, MailServer{}, "")) }},
		{name: "RemoveMailServer", call: func(ctx context.Context, c *Client) error { return ok(c.RemoveMailServer(ctx)) }},
		{name: "RemoveAlertDevice", call: func(ctx context.Context, c *Client) error { return ok(c.RemoveAlertDevice(ctx, 1)) }},
		{name: "SetAlert/mine", call: func(ctx context.Context, c *Client) error { return ok(c.SetAlert(ctx, 0, "immich", true)) }},
		{name: "SetAlert/person", call: func(ctx context.Context, c *Client) error { return ok(c.SetAlert(ctx, 1, "immich", true)) }},
		{name: "MonitoringApply", call: func(ctx context.Context, c *Client) error { return ok(c.MonitoringApply(ctx, true, "digest")) }},
		{name: "ResolverPlan", call: func(ctx context.Context, c *Client) error { return ok(c.ResolverPlan(ctx, true)) }},
		{name: "ResolverApply", call: func(ctx context.Context, c *Client) error { return ok(c.ResolverApply(ctx, true, "digest")) }},
		{name: "SchedulerJobs", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.SchedulerJobs(ctx)) }},
		{name: "TLSRenewal", call: func(ctx context.Context, c *Client) error { return ok(c.TLSRenewal(ctx)) }},
		{name: "TLSIssuancePlans", call: func(ctx context.Context, c *Client) error { return ok(c.TLSIssuancePlans(ctx)) }},
		{name: "TLSIssuanceApprovals", call: func(ctx context.Context, c *Client) error { return ok(c.TLSIssuanceApprovals(ctx)) }},
		{name: "TLSIssuanceApprove", call: func(ctx context.Context, c *Client) error {
			return ok(c.TLSIssuanceApprove(ctx, "cert", "digest", true, true, "auto"))
		}},
		{name: "TLSIssuanceApply", call: func(ctx context.Context, c *Client) error { return ok(c.TLSIssuanceApply(ctx, "cert")) }},
		{name: "TLSIssuanceCredentials", call: func(ctx context.Context, c *Client) error {
			return ok2(c.TLSIssuanceCredentials(ctx, "cloudflare", map[string]string{"token": "t"}))
		}},
		{name: "TLSReregisterAccount", call: func(ctx context.Context, c *Client) error { return c.TLSReregisterAccount(ctx, "cert", true) }},
		{name: "TLSAccountTerms", call: func(ctx context.Context, c *Client) error { return ok(c.TLSAccountTerms(ctx, "cert")) }},
		{name: "DashboardAddress", call: func(ctx context.Context, c *Client) error { return ok(c.DashboardAddress(ctx)) }},
		{name: "SetDashboardAddress", call: func(ctx context.Context, c *Client) error { return ok(c.SetDashboardAddress(ctx, "home", "lan")) }},
		{name: "LocalCAReport", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCAReport(ctx)) }},
		{name: "LocalCACreate", call: func(ctx context.Context, c *Client) error { return ok2(c.LocalCACreate(ctx)) }},
		{name: "LocalCARoot/pem", body: "PEM", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCARoot(ctx, "pem")) }},
		{name: "LocalCARoot/der", body: "DER", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCARoot(ctx, "der")) }},
		{name: "LocalCALeaves", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCALeaves(ctx)) }},
		{name: "LocalCAReissue", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCAReissue(ctx, "host")) }},
		{name: "LocalCARotationPlan", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCARotationPlan(ctx)) }},
		{name: "LocalCARotate", call: func(ctx context.Context, c *Client) error { return ok(c.LocalCARotate(ctx, "digest")) }},
		{name: "BackupDestination", call: func(ctx context.Context, c *Client) error { return ok(c.BackupDestination(ctx)) }},
		{name: "BackupDestinationInfo", call: func(ctx context.Context, c *Client) error { return ok(c.BackupDestinationInfo(ctx)) }},
		{name: "BackupSchedules", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.BackupSchedules(ctx)) }},
		{name: "BackupSchedule", call: func(ctx context.Context, c *Client) error { return ok(c.BackupSchedule(ctx, sched)) }},
		{name: "BackupUnschedule", status: 204, call: func(ctx context.Context, c *Client) error { return c.BackupUnschedule(ctx, "jellyfin") }},
		{name: "BackupPolicy", call: func(ctx context.Context, c *Client) error { return ok(c.BackupPolicy(ctx)) }},
		{name: "BackupPolicyPlan", call: func(ctx context.Context, c *Client) error {
			return ok(c.BackupPolicyPlan(ctx, BackupPolicyRequest{}))
		}},
		{name: "BackupPolicyApply", call: func(ctx context.Context, c *Client) error {
			return ok(c.BackupPolicyApply(ctx, BackupPolicyRequest{}))
		}},
		{name: "BackupRecipients", call: func(ctx context.Context, c *Client) error { return ok(c.BackupRecipients(ctx)) }},
		{name: "BackupRecipientAdd", call: func(ctx context.Context, c *Client) error { return ok(c.BackupRecipientAdd(ctx, "age1key", "label")) }},
		{name: "BackupRecipientRemove", call: func(ctx context.Context, c *Client) error { return ok(c.BackupRecipientRemove(ctx, "abc123")) }},
		{name: "BackupIdentity", call: func(ctx context.Context, c *Client) error { return ok(c.BackupIdentity(ctx)) }},
		{name: "BackupIdentityAck", call: func(ctx context.Context, c *Client) error { return ok(c.BackupIdentityAck(ctx)) }},
		{name: "BackupIdentityExport", call: func(ctx context.Context, c *Client) error { return ok(c.BackupIdentityExport(ctx)) }},
		{name: "BackupIdentityRotate", call: func(ctx context.Context, c *Client) error { return ok(c.BackupIdentityRotate(ctx)) }},
		{name: "BackupIdentityRewrap", call: func(ctx context.Context, c *Client) error { return ok(c.BackupIdentityRewrap(ctx)) }},
		{name: "UpdatesList", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.UpdatesList(ctx)) }},
		{name: "UpdatesListMajor", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.UpdatesListMajor(ctx, "paperless")) }},
		{name: "ApplyUpdateMajor", call: func(ctx context.Context, c *Client) error {
			return ok2(c.ApplyUpdateMajor(ctx, "jellyfin", true, "pw", nil, nil, true))
		}},
		{name: "ApplyUpdate", call: func(ctx context.Context, c *Client) error {
			return ok2(c.ApplyUpdate(ctx, "jellyfin", true, "pw", nil))
		}},
		{name: "ApplyUpdateCraft", call: func(ctx context.Context, c *Client) error {
			return ok2(c.ApplyUpdateCraft(ctx, "jellyfin", true, "pw", nil, &CraftApply{}))
		}},
		{name: "DataMigrationStatus", call: func(ctx context.Context, c *Client) error { return ok(c.DataMigrationStatus(ctx)) }},
		{name: "DataMigrationPlan", call: func(ctx context.Context, c *Client) error { return ok(c.DataMigrationPlan(ctx, "m1")) }},
		{name: "DataMigrationApprove", call: func(ctx context.Context, c *Client) error {
			return ok(c.DataMigrationApprove(ctx, "m1", "digest", true))
		}},
		{name: "DataMigrationRemoveVolumes", call: func(ctx context.Context, c *Client) error {
			return ok(c.DataMigrationRemoveVolumes(ctx, "m1", []string{"vol"}))
		}},
		{name: "PlatformUpdates", call: func(ctx context.Context, c *Client) error { return ok(c.PlatformUpdates(ctx)) }},
		{name: "PlatformVerify", call: func(ctx context.Context, c *Client) error {
			return ok(c.PlatformVerify(ctx, "daemon", "a", "b", "c", false))
		}},
		{name: "PlatformApply", call: func(ctx context.Context, c *Client) error {
			return ok(c.PlatformApply(ctx, "daemon", "a", "b", "c", false, "digest"))
		}},
		{name: "PlatformClearApply", call: func(ctx context.Context, c *Client) error { return ok(c.PlatformClearApply(ctx)) }},
		{name: "PlatformRollback", call: func(ctx context.Context, c *Client) error { return ok(c.PlatformRollback(ctx, "daemon", false)) }},
		{name: "TrustKeys", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.TrustKeys(ctx)) }},
		{name: "TrustKeyAdd", call: func(ctx context.Context, c *Client) error { return ok(c.TrustKeyAdd(ctx, "pub", "label")) }},
		{name: "TrustKeyReplace", call: func(ctx context.Context, c *Client) error { return ok(c.TrustKeyReplace(ctx, "key1", "pub", "label")) }},
		{name: "TrustKeyRemove", status: 204, call: func(ctx context.Context, c *Client) error { return c.TrustKeyRemove(ctx, "key1") }},
		{name: "CraftApps", call: func(ctx context.Context, c *Client) error { return ok(c.CraftApps(ctx)) }},
		{name: "CraftStatus", call: func(ctx context.Context, c *Client) error { return ok(c.CraftStatus(ctx)) }},
		{name: "CraftPlan", call: func(ctx context.Context, c *Client) error { return ok(c.CraftPlan(ctx, CraftRequest{})) }},
		{name: "CraftBuild", call: func(ctx context.Context, c *Client) error { return ok(c.CraftBuild(ctx, CraftRequest{})) }},
		{name: "CraftTrustKeys", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.CraftTrustKeys(ctx)) }},
		{name: "CraftTrustKeyAdd", call: func(ctx context.Context, c *Client) error { return ok(c.CraftTrustKeyAdd(ctx, "pub", "label")) }},
		{name: "CraftTrustKeyReplace", call: func(ctx context.Context, c *Client) error {
			return ok(c.CraftTrustKeyReplace(ctx, "key1", "pub", "label"))
		}},
		{name: "CraftTrustKeyRemove", status: 204, call: func(ctx context.Context, c *Client) error { return c.CraftTrustKeyRemove(ctx, "key1") }},
		{name: "CraftFilesStatus", call: func(ctx context.Context, c *Client) error { return ok(c.CraftFilesStatus(ctx)) }},
		{name: "CraftFilesPlan", call: func(ctx context.Context, c *Client) error {
			return ok(c.CraftFilesPlan(ctx, craftfiles.PlanRequest{}))
		}},
		{name: "CraftFilesApprove", call: func(ctx context.Context, c *Client) error {
			return ok(c.CraftFilesApprove(ctx, craftfiles.ApproveRequest{}))
		}},
		{name: "CraftFilesLocalOnly", call: func(ctx context.Context, c *Client) error { return ok(c.CraftFilesLocalOnly(ctx, "nextcloud", true)) }},
		{name: "CraftFilesLaunch", call: func(ctx context.Context, c *Client) error { return ok(c.CraftFilesLaunch(ctx, "nextcloud")) }},
		{name: "SecretKeyStatus", call: func(ctx context.Context, c *Client) error { return ok(c.SecretKeyStatus(ctx)) }},
		{name: "SecretRekey", call: func(ctx context.Context, c *Client) error { return ok(c.SecretRekey(ctx)) }},
		{name: "DriftReview", body: list, call: func(ctx context.Context, c *Client) error { return ok(c.DriftReview(ctx, "jellyfin")) }},
		{name: "DriftResolve", call: func(ctx context.Context, c *Client) error { return ok(c.DriftResolve(ctx, "jellyfin", "keep")) }},
		{name: "DriftLive", call: func(ctx context.Context, c *Client) error { return ok(c.DriftLive(ctx, "jellyfin")) }},
		{name: "DriftSchedule", call: func(ctx context.Context, c *Client) error { return ok(c.DriftSchedule(ctx)) }},
		{name: "DriftScheduleSave", call: func(ctx context.Context, c *Client) error { return ok(c.DriftScheduleSave(ctx, 3600, true)) }},
		{name: "SetupStatus", call: func(ctx context.Context, c *Client) error { return ok(c.SetupStatus(ctx)) }},
		{name: "SetupUpdate", call: func(ctx context.Context, c *Client) error {
			s := "done"
			return ok(c.SetupUpdate(ctx, "domain", &s, nil, nil, nil))
		}},
		{name: "SSOAccess", call: func(ctx context.Context, c *Client) error { return ok(c.SSOAccess(ctx, "tok")) }},
		{name: "SSOStatus", call: func(ctx context.Context, c *Client) error { return ok(c.SSOStatus(ctx)) }},
		{name: "SSOPlan", call: func(ctx context.Context, c *Client) error { return ok(c.SSOPlan(ctx, sso.PlanRequest{})) }},
		{name: "SSOApprove", call: func(ctx context.Context, c *Client) error { return ok(c.SSOApprove(ctx, sso.ApproveRequest{})) }},
		{name: "SSOApply", call: func(ctx context.Context, c *Client) error { return ok(c.SSOApply(ctx)) }},
		{name: "SSOLink", call: func(ctx context.Context, c *Client) error { return ok(c.SSOLink(ctx, "pw", "https://h")) }},
		{name: "SSOLinkPending", call: func(ctx context.Context, c *Client) error { return ok(c.SSOLinkPending(ctx)) }},
		{name: "SSOLinkConfirm", call: func(ctx context.Context, c *Client) error { return ok(c.SSOLinkConfirm(ctx, "pw")) }},
		{name: "SSOLinkDiscard", status: 204, call: func(ctx context.Context, c *Client) error { return c.SSOLinkDiscard(ctx, "pw") }},
		{name: "SSOUnlink", call: func(ctx context.Context, c *Client) error { return ok(c.SSOUnlink(ctx, "pw")) }},
		{name: "SSODisable", call: func(ctx context.Context, c *Client) error { return ok(c.SSODisable(ctx)) }},
		{name: "People", call: func(ctx context.Context, c *Client) error { return ok(c.People(ctx)) }},
		{name: "AddPerson", call: func(ctx context.Context, c *Client) error { return ok(c.AddPerson(ctx, PersonAdd{})) }},
		{name: "AdoptPerson", call: func(ctx context.Context, c *Client) error { return ok(c.AdoptPerson(ctx, "alice")) }},
		{name: "EditPerson", call: func(ctx context.Context, c *Client) error { return ok(c.EditPerson(ctx, 7, PersonEdit{})) }},
		{name: "ResetPersonPassword", call: func(ctx context.Context, c *Client) error {
			return ok(c.ResetPersonPassword(ctx, 7, "generate", ""))
		}},
		{name: "ResetPersonSecondFactor", call: func(ctx context.Context, c *Client) error { return ok(c.ResetPersonSecondFactor(ctx, 7)) }},
		{name: "SetPersonActive/enable", call: func(ctx context.Context, c *Client) error { return ok(c.SetPersonActive(ctx, 7, true)) }},
		{name: "SetPersonActive/disable", call: func(ctx context.Context, c *Client) error { return ok(c.SetPersonActive(ctx, 7, false)) }},
		{name: "RemovePerson", call: func(ctx context.Context, c *Client) error { return ok(c.RemovePerson(ctx, 7)) }},
		{name: "GrantPersonApp/user", call: func(ctx context.Context, c *Client) error { return ok(c.GrantPersonApp(ctx, 7, "jellyfin", false)) }},
		{name: "GrantPersonApp/admin", call: func(ctx context.Context, c *Client) error { return ok(c.GrantPersonApp(ctx, 7, "jellyfin", true)) }},
		{name: "RevokePersonApp", call: func(ctx context.Context, c *Client) error { return ok(c.RevokePersonApp(ctx, 7, "jellyfin")) }},
		{name: "ResolvePersonDrift", call: func(ctx context.Context, c *Client) error {
			return ok(c.ResolvePersonDrift(ctx, 7, "adopt", "generate"))
		}},
	}
}

// contractSkips are exported methods that issue no request.
var contractSkips = map[string]string{
	"BaseURL": "returns the configured base URL; no request",
	"Token":   "returns the configured bearer token; no request",
}

// contractExemptRows are PARITY rows whose CLI column names a command but
// which no apiclient method serves; each carries the reason.
var contractExemptRows = map[string]string{
	"GET /api/v1/backups/schedules/{package}": "PARITY notes: the CLI sees schedules through the listing (BackupSchedules); only the dashboard inspects one package",
}

func TestContractClientMatchesParity(t *testing.T) {
	rows := loadParity(t)
	stub, client := newContractStub(t, rows)
	calls := contractCalls()
	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			stub.mu.Lock()
			stub.status, stub.body = tc.status, tc.body
			if stub.status == 0 {
				stub.status = http.StatusOK
			}
			if stub.body == "" && stub.status != http.StatusNoContent {
				stub.body = obj
			}
			stub.calls, stub.undocumented = nil, nil
			stub.mu.Unlock()
			if err := tc.call(context.Background(), client); err != nil {
				t.Fatalf("call failed: %v", err)
			}
			stub.mu.Lock()
			defer stub.mu.Unlock()
			if len(stub.undocumented) > 0 {
				t.Fatalf("client hit undocumented route(s) not in docs/PARITY.md: %v", stub.undocumented)
			}
			if len(stub.calls) == 0 {
				t.Fatalf("client issued no request")
			}
		})
	}

	// Every CLI-claimed PARITY row must be served by some client call.
	var missing []string
	for _, row := range rows {
		if len(row.CLI) == 0 || row.Path == "/" {
			continue
		}
		if stub.hit[row.pattern()] {
			continue
		}
		if _, exempt := contractExemptRows[row.pattern()]; exempt {
			continue
		}
		missing = append(missing, row.pattern()+" (cli "+strings.Join(row.CLI, ",")+")")
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Errorf("PARITY rows with a CLI command that no client call reaches:\n  %s", strings.Join(missing, "\n  "))
	}
	for pattern, reason := range contractExemptRows {
		if reason == "" {
			t.Errorf("exemption %q has no reason", pattern)
		}
		if stub.hit[pattern] {
			t.Errorf("exemption %q is stale: a client call now reaches it", pattern)
		}
	}
}

// TestContractCoversEveryExportedMethod fails when a new exported client
// method is added without a contract call (or a documented skip).
func TestContractCoversEveryExportedMethod(t *testing.T) {
	src, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	covered := map[string]bool{}
	for _, tc := range contractCalls() {
		covered[strings.SplitN(tc.name, "/", 2)[0]] = true
	}
	for _, e := range src {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		data, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			rest, found := strings.CutPrefix(line, "func (c *Client) ")
			if !found {
				continue
			}
			name, _, _ := strings.Cut(rest, "(")
			if name == "" || name[0] < 'A' || name[0] > 'Z' {
				continue
			}
			if _, skip := contractSkips[name]; skip {
				continue
			}
			if !covered[name] {
				t.Errorf("exported method %s (%s) has no contract call", name, e.Name())
			}
		}
	}
}

func TestContractErrorBodyMapsToStatusError(t *testing.T) {
	rows := loadParity(t)
	stub, client := newContractStub(t, rows)
	stub.status, stub.body = http.StatusForbidden, `{"error":"nope: owner only"}`
	_, err := client.GetConfig(context.Background())
	var se *StatusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want *StatusError", err)
	}
	if se.Status != http.StatusForbidden || !strings.Contains(se.Body, "nope: owner only") {
		t.Fatalf("StatusError = %+v, want 403 carrying the server message", se)
	}
	if !strings.Contains(se.Error(), "nope: owner only") || !strings.Contains(se.Error(), "/api/v1/config") {
		t.Fatalf("Error() = %q", se.Error())
	}
}
