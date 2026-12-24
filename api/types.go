// Package api describes the public JSON wire types, independent of stores.
//
//go:generate go run ../tools/apigen -out ../web/src/api/generated.ts
package api

type Problem struct {
	Code      string `json:"code"`
	RequestID string `json:"requestId"`
}

type Health struct {
	Status string `json:"status"`
}

type Endpoint struct {
	Name, Method, Path string
	Result, Input      any
}

var Endpoints = []Endpoint{
	{"assistantContext", "POST", "/api/v1/ai/context", AssistantContext{}, AssistantSources{}},
	{"assistantAsk", "POST", "/api/v1/ai/ask", AssistantTurn{}, AssistantAsk{}},
	{"assistantSession", "POST", "/api/v1/ai/session", AssistantSession{}, AssistantSessionRef{}},
	{"assistantModels", "GET", "/api/v1/ai/models", AssistantModels{}, nil},
	{"assistantOrderReview", "POST", "/api/v1/ai/models/review", Ticket{}, AssistantOrderReview{}},
	{"assistantOrderApply", "POST", "/api/v1/ai/models/apply", AssistantOrder{}, AssistantOrderApply{}},
	{"assistantStatus", "GET", "/api/v1/ai/status", AssistantStatus{}, nil},
	{"assistantCheck", "POST", "/api/v1/ai/check", AssistantStatus{}, AssistantCheck{}},

	{"migrationList", "POST", "/api/v1/delivery/migrations", MigrationPage{}, MigrationQuery{}},
	{"migrationDetail", "POST", "/api/v1/delivery/migrations/detail", JobMigration{}, MigrationRef{}},
	{"migrationReview", "POST", "/api/v1/delivery/migrations/review", Ticket{}, MigrationReview{}},
	{"migrationApply", "POST", "/api/v1/delivery/migrations/apply", JobMigration{}, MigrationApply{}},

	{"releasePreview", "POST", "/api/v1/delivery/releases/preview", ReleaseDetail{}, ReleaseInput{}},
	{"releaseReview", "POST", "/api/v1/delivery/releases/review", Ticket{}, ReleaseReview{}},
	{"releaseApply", "POST", "/api/v1/delivery/releases/apply", ProductionRelease{}, ReleaseApply{}},
	{"releaseDetail", "POST", "/api/v1/delivery/releases/detail", ReleaseDetail{}, ReleaseRef{}},
	{"releaseList", "POST", "/api/v1/delivery/releases", ReleasePage{}, ReleaseQuery{}},

	{"deployTargets", "POST", "/api/v1/delivery/targets", TargetPage{}, ProjectRef{}},
	{"targetReview", "POST", "/api/v1/delivery/targets/review", Ticket{}, TargetReview{}},
	{"targetApply", "POST", "/api/v1/delivery/targets/apply", DeployTarget{}, TargetApply{}},
	{"deployPreview", "POST", "/api/v1/delivery/deployments/preview", DeployPlan{}, DeployInput{}},
	{"deployReview", "POST", "/api/v1/delivery/deployments/review", Ticket{}, DeployReview{}},
	{"deployApply", "POST", "/api/v1/delivery/deployments/apply", Deployment{}, DeployApply{}},
	{"deployHistory", "POST", "/api/v1/delivery/deployments", DeploymentPage{}, DeploymentQuery{}},
	{"deployInspect", "POST", "/api/v1/delivery/deployments/inspect", Deployment{}, DeployRef{}},
	{"deployCheckReview", "POST", "/api/v1/delivery/deployments/reconcile-review", Ticket{}, DeployReview{}},
	{"deployCheck", "POST", "/api/v1/delivery/deployments/reconcile", Deployment{}, DeployApply{}},

	{"deliveryArtifacts", "POST", "/api/v1/delivery/artifacts", ArtifactPage{}, ArtifactQuery{}},
	{"deliveryVerify", "POST", "/api/v1/delivery/artifacts/verify", ArtifactEntry{}, ArtifactRef{}},
	{"deliveryPruneReview", "POST", "/api/v1/delivery/artifacts/review", Ticket{}, ArtifactReview{}},
	{"deliveryPrune", "POST", "/api/v1/delivery/artifacts/prune", Done{}, ArtifactApply{}},

	{"deliveryBuilds", "POST", "/api/v1/delivery/builds", BuildPage{}, ProjectRef{}},
	{"deliveryBuildReview", "POST", "/api/v1/delivery/builds/review", Ticket{}, BuildReview{}},
	{"deliveryBuildApply", "POST", "/api/v1/delivery/builds/apply", BuildProfile{}, BuildApply{}},

	{"repoHooks", "POST", "/api/v1/delivery/hooks", RepoHooks{}, RepoLookup{}},
	{"repoHookReview", "POST", "/api/v1/delivery/hooks/review", Ticket{}, RepoHookReview{}},
	{"repoHookApply", "POST", "/api/v1/delivery/hooks/apply", RepoTrigger{}, RepoHookApply{}},
	{"repoPoll", "POST", "/api/v1/delivery/hooks/poll", RepoReceipt{}, RepoHookRef{}},

	{"repositories", "POST", "/api/v1/delivery/repositories", RepoPage{}, ProjectRef{}},
	{"repoReview", "POST", "/api/v1/delivery/repositories/review", Ticket{}, RepoReview{}},
	{"repoApply", "POST", "/api/v1/delivery/repositories/apply", RepoSet{}, RepoApply{}},
	{"repoLock", "POST", "/api/v1/delivery/repositories/lock", RepoLock{}, RepoRef{}},

	{"opsList", "GET", "/api/v1/ops", OpsPage{}, nil},
	{"opsPreview", "POST", "/api/v1/ops/preview", OpsPreview{}, OpsChange{}},
	{"opsReview", "POST", "/api/v1/ops/review", Ticket{}, OpsReview{}},
	{"opsApply", "POST", "/api/v1/ops/apply", OpsReceipt{}, OpsApply{}},
	{"opsDetail", "POST", "/api/v1/ops/detail", OpsDetail{}, OpsRef{}},

	{"logRenew", "POST", "/api/v1/logs/renew", Done{}, LogCursor{}},

	{"logSources", "GET", "/api/v1/logs", LogSources{}, nil},
	{"logReview", "POST", "/api/v1/logs/review", Ticket{}, LogReview{}},
	{"logApply", "POST", "/api/v1/logs/apply", LogSource{}, LogApply{}},
	{"logOpen", "POST", "/api/v1/logs/open", LogCursor{}, LogRequest{}},
	{"logPoll", "POST", "/api/v1/logs/poll", LogPage{}, LogCursor{}},
	{"logExport", "POST", "/api/v1/logs/export", LogPage{}, LogCursor{}},
	{"logClose", "POST", "/api/v1/logs/close", Done{}, LogCursor{}},

	{"graphRules", "POST", "/api/v1/engine/rules", GraphRules{}, GraphRef{}},
	{"graphTrial", "POST", "/api/v1/engine/rules/trial", RuleTrial{}, RuleSpec{}},
	{"graphRuleReview", "POST", "/api/v1/engine/rules/review", Ticket{}, RuleReview{}},
	{"graphRuleApply", "POST", "/api/v1/engine/rules/apply", GraphRule{}, RuleApply{}},
	{"graphInvoke", "POST", "/api/v1/engine/invoke", RuleOutcome{}, RuleInvoke{}},

	{"serviceList", "GET", "/api/v1/services", ServicesPage{}, nil},
	{"serviceDetail", "POST", "/api/v1/services/detail", ServiceDetail{}, ServiceRef{}},
	{"serviceReview", "POST", "/api/v1/services/review", Ticket{}, ServiceReview{}},
	{"serviceApply", "POST", "/api/v1/services/apply", ServicePolicy{}, ServiceApply{}},
	{"serviceProbe", "POST", "/api/v1/services/probe", ServiceDetail{}, ServiceRef{}},

	{"sshDetail", "POST", "/api/v1/ssh/detail", SSHDetail{}, NodeRef{}},
	{"sshObserve", "POST", "/api/v1/ssh/observe", SSHResult{}, SSHRef{}},
	{"sshReview", "POST", "/api/v1/ssh/review", Ticket{}, SSHReview{}},
	{"sshApply", "POST", "/api/v1/ssh/apply", SSHBinding{}, SSHApply{}},
	{"sshProbe", "POST", "/api/v1/ssh/probe", SSHResult{}, SSHRef{}},

	{"projectSearch", "POST", "/api/v1/projects/search", ProjectPage{}, ProjectQuery{}},
	{"projectDetail", "POST", "/api/v1/projects/detail", ProjectDetail{}, ProjectRef{}},
	{"projectPreview", "POST", "/api/v1/projects/preview", ProjectImpact{}, ProjectChange{}},
	{"projectReview", "POST", "/api/v1/projects/review", Ticket{}, ProjectReview{}},
	{"projectApply", "POST", "/api/v1/projects/apply", Project{}, ApplyProject{}},
	{"projectCheck", "POST", "/api/v1/projects/check", Done{}, ProjectUse{}},

	{"graphStart", "POST", "/api/v1/engine/start", GraphRun{}, StartGraph{}},
	{"graphHistory", "POST", "/api/v1/engine/history", []GraphRun{}, GraphRef{}},
	{"graphProgress", "POST", "/api/v1/engine/progress", RunDetail{}, RunRef{}},
	{"graphCancel", "POST", "/api/v1/engine/cancel", Done{}, RunRef{}},
	{"graphSteps", "GET", "/api/v1/engine/steps", []StepSpec{}, nil},
	{"graphList", "GET", "/api/v1/engine", []GraphSummary{}, nil},
	{"graphDetail", "POST", "/api/v1/engine/detail", GraphRecord{}, GraphRef{}},
	{"graphSave", "POST", "/api/v1/engine/save", GraphSummary{}, SaveGraph{}},
	{"graphPreview", "POST", "/api/v1/engine/preview", GraphPreview{}, SaveGraph{}},
	{"graphPublish", "POST", "/api/v1/engine/publish", GraphVersion{}, PublishGraph{}},
	{"graphVersion", "POST", "/api/v1/engine/version", PublishedGraph{}, GraphRef{}},

	{"licenseSearch", "POST", "/api/v1/licenses/search", LicensePage{}, LicenseQuery{}},
	{"licenseDetail", "POST", "/api/v1/licenses/detail", LicenseDetail{}, LicenseRef{}},
	{"licensePreview", "POST", "/api/v1/licenses/preview", LicenseImpact{}, LicenseChange{}},
	{"licenseReview", "POST", "/api/v1/licenses/review", Ticket{}, LicenseReview{}},
	{"licenseApply", "POST", "/api/v1/licenses/apply", LicenseResult{}, ApplyLicense{}},

	{"productList", "GET", "/api/v1/products", []Product{}, nil},
	{"productDetail", "POST", "/api/v1/products/detail", ProductDetail{}, ProductRef{}},
	{"productPreview", "POST", "/api/v1/products/preview", ProductImpact{}, ProductChange{}},
	{"productReview", "POST", "/api/v1/products/review", Ticket{}, ProductReview{}},
	{"productApply", "POST", "/api/v1/products/apply", Product{}, ApplyProduct{}},

	{"eventBoard", "POST", "/api/v1/events/board", EventBoard{}, NodeRef{}},
	{"eventFeed", "POST", "/api/v1/events/feed", EventPage{}, FeedQuery{}},
	{"eventWindow", "POST", "/api/v1/events/window", WindowStatus{}, Window{}},
	{"eventFollow", "POST", "/api/v1/events/follow", Follow{}, Follow{}},
	{"noticesList", "POST", "/api/v1/notices/list", NoticeList{}, NoticeQuery{}},
	{"noticesRead", "POST", "/api/v1/notices/read", Notice{}, MarkNotice{}},

	{"telemetryNodes", "GET", "/api/v1/telemetry/nodes", []Node{}, nil},
	{"telemetryRead", "POST", "/api/v1/telemetry/read", PropertyView{}, NodeRef{}},
	{"telemetryEvents", "POST", "/api/v1/telemetry/events", ObservationPage{}, ObservationsQuery{}},
	{"telemetryHistory", "POST", "/api/v1/telemetry/history", ObservationPage{}, ObservationsQuery{}},
	{"telemetryDesire", "POST", "/api/v1/telemetry/desire", DesiredValue{}, Desire{}},

	{"deviceList", "GET", "/api/v1/devices", []Device{}, nil},
	{"devicePreview", "POST", "/api/v1/devices/preview", DeviceImpact{}, DeviceChange{}},
	{"deviceReview", "POST", "/api/v1/devices/review", Ticket{}, DeviceReview{}},
	{"deviceApply", "POST", "/api/v1/devices/apply", DeviceResult{}, ApplyDevice{}},

	{"nodeGroups", "GET", "/api/v1/nodes/groups", []NodeGroup{}, nil},
	{"nodeGroupPreview", "POST", "/api/v1/nodes/groups/preview", NodeGroupImpact{}, NodeGroup{}},
	{"nodeGroupReview", "POST", "/api/v1/nodes/groups/review", Ticket{}, NodeGroupReview{}},
	{"nodeGroupSave", "POST", "/api/v1/nodes/groups/save", NodeGroup{}, SaveNodeGroup{}},
	{"nodeFreeze", "POST", "/api/v1/nodes/groups/freeze", FrozenGroup{}, NodeGroup{}},
	{"nodeSnapshots", "POST", "/api/v1/nodes/groups/snapshots", []FrozenGroup{}, NodeRef{}},
	{"nodeApprovalReview", "POST", "/api/v1/nodes/groups/approval/review", Ticket{}, FreezeReview{}},
	{"nodeApproval", "POST", "/api/v1/nodes/groups/approval", Done{}, ApproveGroup{}},
	{"nodeValidate", "POST", "/api/v1/nodes/groups/validate", FrozenGroup{}, FreezeRef{}},

	{"nodeTypes", "GET", "/api/v1/nodes/types", []NodeType{}, nil},
	{"nodeVersion", "POST", "/api/v1/nodes/types/version", NodeType{}, TypeRef{}},
	{"nodeCompare", "POST", "/api/v1/nodes/types/compare", TypeImpact{}, NodeType{}},
	{"nodePublish", "POST", "/api/v1/nodes/types/publish", NodeType{}, PublishNodeType{}},
	{"nodeList", "GET", "/api/v1/nodes", []Node{}, nil},
	{"nodeDetail", "POST", "/api/v1/nodes/detail", NodeDetail{}, NodeRef{}},
	{"nodePreview", "POST", "/api/v1/nodes/preview", NodeImpact{}, NodeChange{}},
	{"nodeReview", "POST", "/api/v1/nodes/review", Ticket{}, NodeReview{}},
	{"nodeSave", "POST", "/api/v1/nodes/save", Node{}, SaveNode{}},

	{"catalogSearch", "POST", "/api/v1/catalog/search", CatalogPage{}, CatalogQuery{}},
	{"catalogSuggest", "POST", "/api/v1/catalog/suggest", CatalogPage{}, CatalogQuery{}},
	{"catalogExport", "POST", "/api/v1/catalog/export", CatalogPage{}, CatalogQuery{}},

	{"vaultList", "GET", "/api/v1/vault", []Credential{}, nil},
	{"vaultUsers", "GET", "/api/v1/vault/recipients", []Recipient{}, nil},
	{"vaultPreview", "POST", "/api/v1/vault/preview", VaultImpact{}, VaultChange{}},
	{"vaultReview", "POST", "/api/v1/vault/review", Ticket{}, VaultReview{}},
	{"vaultApply", "POST", "/api/v1/vault/apply", Credential{}, VaultApply{}},
	{"vaultReferences", "GET", "/api/v1/vault/references", []VaultReference{}, nil},
	{"vaultProbe", "POST", "/api/v1/vault/probe", Done{}, VaultUse{}},

	{"health", "GET", "/healthz", Health{}, nil},
	{"ready", "GET", "/readyz", Health{}, nil},
	{"modules", "GET", "/api/v1/modules", []ModuleStatus{}, nil},
	{"previewModule", "POST", "/api/v1/modules/{id}/preview", ModuleImpact{}, ModulePreview{}},
	{"applyModule", "POST", "/api/v1/modules/apply", ModuleState{}, ModuleConfirm{}},
	{"setup", "GET", "/api/v1/setup", SetupStatus{}, nil},
	{"bootstrap", "POST", "/api/v1/setup", Done{}, Bootstrap{}},
	{"login", "POST", "/api/v1/login", Done{}, Login{}},
	{"me", "GET", "/api/v1/me", Account{}, nil},
	{"logout", "POST", "/api/v1/logout", Done{}, nil},
	{"password", "POST", "/api/v1/me/password", Done{}, PasswordChange{}},
	{"sessions", "GET", "/api/v1/me/sessions", []ActiveSession{}, nil},
	{"revoke", "POST", "/api/v1/me/sessions/revoke", Done{}, RevokeSession{}},
	{"switchSpace", "POST", "/api/v1/me/switch", Done{}, SwitchSpace{}},
	{"createSpace", "POST", "/api/v1/spaces", Space{}, CreateSpace{}},
	{"audit", "GET", "/api/v1/iam/audit", []AuditEntry{}, nil},
	{"objects", "POST", "/api/v1/objects/list", []VisibleObject{}, ObjectQuery{}},
	{"objectCount", "POST", "/api/v1/objects/count", ObjectCount{}, ObjectQuery{}},
	{"exportObjects", "POST", "/api/v1/objects/export", []Object{}, ObjectQuery{}},
	{"object", "POST", "/api/v1/objects/detail", VisibleObject{}, ObjectRef{}},
	{"requestReview", "POST", "/api/v1/objects/reviews", Review{}, ObjectRef{}},
	{"approveReview", "POST", "/api/v1/objects/reviews/approve", Review{}, ReviewRef{}},
	{"executeReview", "POST", "/api/v1/objects/reviews/execute", Review{}, ReviewRef{}},
	{"deploy", "POST", "/api/v1/objects/deploy", Operation{}, ObjectRef{}},
	{"operate", "POST", "/api/v1/objects/operate", Operation{}, ObjectRef{}},
	{"capabilities", "GET", "/api/v1/me/capabilities", Capabilities{}, nil},
	{"effectivePermissions", "POST", "/api/v1/iam/effective-permissions/preview", []Capabilities{}, PermissionQuery{}},
	{"authorization", "GET", "/api/v1/iam/authorization", Authorization{}, nil},
	{"previewChange", "POST", "/api/v1/iam/changes/preview", ChangeImpact{}, RoleChange{}},
	{"authenticator", "GET", "/api/v1/me/authenticator", Authenticator{}, nil},
	{"beginAuthenticator", "POST", "/api/v1/me/authenticator/begin", Enrollment{}, Proof{}},
	{"enableAuthenticator", "POST", "/api/v1/me/authenticator/enable", Done{}, ActivateAuthenticator{}},
	{"cancelAuthenticator", "POST", "/api/v1/me/authenticator/cancel", Done{}, Done{}},
	{"disableAuthenticator", "POST", "/api/v1/me/authenticator/disable", Done{}, Proof{}},
	{"cancelConfirmation", "POST", "/api/v1/me/confirmations/cancel", Done{}, CancelTicket{}},
	{"applyChange", "POST", "/api/v1/iam/changes/apply", ChangeReceipt{}, ConfirmChange{}},
	{"createRole", "POST", "/api/v1/iam/roles", Role{}, RoleCreate{}},
	{"copyRole", "POST", "/api/v1/iam/roles/copy", Role{}, RoleCopy{}},
	{"updateRole", "POST", "/api/v1/iam/roles/update", Role{}, RoleUpdate{}},
	{"createGroup", "POST", "/api/v1/iam/groups", GrantGroup{}, GroupCreate{}},
	{"updateGroup", "POST", "/api/v1/iam/groups/update", GrantGroup{}, GroupUpdate{}},
	{"grant", "POST", "/api/v1/iam/bindings", Binding{}, Grant{}},
	{"withdraw", "POST", "/api/v1/iam/bindings/revoke", Done{}, Withdrawal{}},
	{"delegate", "POST", "/api/v1/iam/delegation", Limit{}, Delegate{}},
	{"withdrawLimit", "POST", "/api/v1/iam/delegation/revoke", Done{}, Withdrawal{}},
	{"members", "GET", "/api/v1/iam/members", []Member{}, nil},
	{"addMember", "POST", "/api/v1/iam/members", Member{}, AddMember{}},
	{"updateMember", "POST", "/api/v1/iam/members/status", Done{}, UpdateMember{}},
}
