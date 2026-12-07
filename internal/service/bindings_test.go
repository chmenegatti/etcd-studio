package service

import (
	"reflect"
	"sort"
	"testing"
)

// Todo método exportado de um serviço vira função chamável pelo frontend.
// Esta lista é a superfície exposta: método novo precisa entrar aqui de
// propósito (e nunca configuração interna, como trocar o verificador de
// chaves de host).
func TestServiceBindingSurface(t *testing.T) {
	want := map[string][]string{
		"SettingsService": {"Defaults", "Get", "Save"},
		"AppService":      {"Info", "OpenLogDir", "ReportError", "RevealFile"},
		"ConnectionService": {"Connect", "Delete", "Disconnect", "DiscoverContainers", "Duplicate", "ExportProfiles",
			"ImportProfiles", "List", "MoveToGroup", "RenameGroup", "Reorder", "SSHConfigHosts", "Save", "SetFavorite",
			"SetGroups", "Statuses", "Test", "TrustHostKey"},
		"KeysService":     {"GetKey", "KeyPrefs", "ListChildren", "ResolvePath", "SetAutoRefresh", "ToggleBookmark"},
		"EditService":     {"Create", "Delete", "Duplicate", "History", "HistoryValues", "Minify", "Pretty", "Save", "Validate"},
		"BatchService":    {"Apply", "Discard", "PlanDelete", "PlanMove", "PlanRename"},
		"AuditService":    {"Items", "List"},
		"SearchService":   {"Cancel", "ClearHistory", "Export", "Find", "RemoveSaved", "SaveFavorite", "Saved", "Start"},
		"TransferService": {"BackupConfig", "Export", "Inspect", "PlanImport", "RestoreConfig"},
		"EnvDiffService":  {"Cancel", "CompareKeys", "Export", "IgnoreRules", "PlanSync", "Rows", "SaveIgnoreRules", "Start", "Status", "Values"},
		"MVCCService":     {"Changes", "CompareRevisions", "ExportVersions", "Revert", "ValueAt", "Versions"},
		"AdminService": {"AddMember", "Compact", "Defragment", "DisarmAlarm", "MemberImpact", "Metrics", "Overview",
			"PromoteMember", "RemoveMember", "UpdateMember"},
		"MonitorService":    {"Alerts", "ClearHistory", "CollectNow", "Dashboard"},
		"SchemaService":     {"Delete", "List", "Matches", "ReadFile", "Save", "Test", "Validate"},
		"TemplateService":   {"Delete", "FromPrefix", "List", "Plan", "Render", "Save"},
		"KeyDocsService":    {"AddComment", "DeleteComment", "Get", "List", "Save"},
		"WorkspaceService":  {"Create", "Delete", "List", "MoveConnection", "Switch", "Update"},
		"AutomationService": {"Applied", "Cancel", "Delete", "Dismiss", "List", "PlanSync", "Run", "Runs", "Save"},
		"DependencyService": {"Graph"},
		"UpdateService":     {"Check", "Download", "Info", "Install"},
		"TerminalService":   {"ClearHistory", "Complete", "DeleteFavorite", "Favorites", "History", "Run", "SaveFavorite", "Spec", "StopWatch"},
	}
	for name, typ := range map[string]reflect.Type{
		"SettingsService":   reflect.TypeOf(&SettingsService{}),
		"AppService":        reflect.TypeOf(&AppService{}),
		"ConnectionService": reflect.TypeOf(&ConnectionService{}),
		"KeysService":       reflect.TypeOf(&KeysService{}),
		"EditService":       reflect.TypeOf(&EditService{}),
		"BatchService":      reflect.TypeOf(&BatchService{}),
		"AuditService":      reflect.TypeOf(&AuditService{}),
		"SearchService":     reflect.TypeOf(&SearchService{}),
		"TransferService":   reflect.TypeOf(&TransferService{}),
		"EnvDiffService":    reflect.TypeOf(&EnvDiffService{}),
		"MVCCService":       reflect.TypeOf(&MVCCService{}),
		"AdminService":      reflect.TypeOf(&AdminService{}),
		"MonitorService":    reflect.TypeOf(&MonitorService{}),
		"TerminalService":   reflect.TypeOf(&TerminalService{}),
		"SchemaService":     reflect.TypeOf(&SchemaService{}),
		"TemplateService":   reflect.TypeOf(&TemplateService{}),
		"KeyDocsService":    reflect.TypeOf(&KeyDocsService{}),
		"WorkspaceService":  reflect.TypeOf(&WorkspaceService{}),
		"AutomationService": reflect.TypeOf(&AutomationService{}),
		"DependencyService": reflect.TypeOf(&DependencyService{}),
		"UpdateService":     reflect.TypeOf(&UpdateService{}),
	} {
		var got []string
		for i := 0; i < typ.NumMethod(); i++ {
			got = append(got, typ.Method(i).Name)
		}
		sort.Strings(got)
		exp := append([]string{}, want[name]...)
		sort.Strings(exp)
		if !reflect.DeepEqual(got, exp) {
			t.Errorf("%s expõe %v; esperado %v", name, got, exp)
		}
	}
}
