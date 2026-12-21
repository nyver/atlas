package app

import (
	"testing"

	"atlas/internal/testutil"
	"atlas/internal/vault"
)

func TestNamedWorkspaceBridgeMethodsAndErrors(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	doc := require(t, a.ReadFile(FileRequest{ref, session.InitialFileID}))
	layout := vault.Layout{
		SidebarWidth: 300, AssistantWidth: 360, ActiveID: doc.FileID,
		Tabs:          []vault.ViewTab{{FileID: doc.FileID, Mode: "edit"}},
		Areas:         []vault.LayoutArea{{ID: "main", ViewKeys: []string{"v1"}, ActiveKey: "v1", Size: 1}},
		Views:         []vault.LayoutView{{ID: "v1", FileID: doc.FileID, AreaID: "main", Mode: "edit"}},
		FocusedAreaID: "main", ActiveViewID: "v1",
	}
	if res := a.SaveNamedWorkspace(NamedWorkspaceSaveRequest{SessionRef: ref, Name: " ",
		Layout: layout}); res.OK || res.Error == nil || res.Error.Code != "WORKSPACE_NAME" {
		t.Fatalf("empty name error: %+v", res)
	}
	saved := require(t, a.SaveNamedWorkspace(NamedWorkspaceSaveRequest{SessionRef: ref, Name: "Проект", Layout: layout}))
	if saved.Revision == "" || saved.Layout.ActiveID != doc.FileID {
		t.Fatalf("saved workspace: %+v", saved)
	}
	if res := a.SaveNamedWorkspace(NamedWorkspaceSaveRequest{SessionRef: ref, Name: "Проект",
		ExpectedRevision: "sha256:old", Layout: layout}); res.OK || res.Error == nil || res.Error.Code != "WORKSPACE_STALE" {
		t.Fatalf("stale update error: %+v", res)
	}
	list := require(t, a.NamedWorkspaces(ref))
	if len(list) != 1 || list[0].Name != "Проект" || list[0].Revision != saved.Revision {
		t.Fatalf("list: %+v", list)
	}
	opened := require(t, a.OpenNamedWorkspace(NamedWorkspaceOpenRequest{SessionRef: ref, Name: "Проект"}))
	if opened.Layout.ActiveID != doc.FileID || len(opened.Layout.Views) != 1 {
		t.Fatalf("open: %+v", opened)
	}
	renamed := require(t, a.RenameNamedWorkspace(NamedWorkspaceRenameRequest{SessionRef: ref,
		Name: "Проект", NewName: "Работа", ExpectedRevision: saved.Revision}))
	if renamed.Name != "Работа" || renamed.Revision == saved.Revision {
		t.Fatalf("rename: %+v", renamed)
	}
	require(t, a.DeleteNamedWorkspace(NamedWorkspaceDeleteRequest{SessionRef: ref,
		Name: "Работа", ExpectedRevision: renamed.Revision}))
	if list := require(t, a.NamedWorkspaces(ref)); len(list) != 0 {
		t.Fatalf("list after delete: %+v", list)
	}
	if res := a.DeleteNamedWorkspace(NamedWorkspaceDeleteRequest{SessionRef: ref, Name: "Работа", ExpectedRevision: "x"}); res.OK || res.Error == nil || res.Error.Code != "WORKSPACE_MISSING" {
		t.Fatalf("missing workspace error: %+v", res)
	}
	if res := a.NamedWorkspaces(SessionRef{"old"}); res.OK || res.Error == nil || res.Error.Code != "SESSION_CLOSED" {
		t.Fatalf("closed session error: %+v", res)
	}
}
