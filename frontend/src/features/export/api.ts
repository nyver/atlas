import { bindings, call, type app } from '../../bridge'
import type * as wailsModels from '../../../wailsjs/go/models'

export type ExportPlan = wailsModels.exporter.Plan
export type ExportWriteResult = wailsModels.exporter.WriteResult
export type ExportTaskView = app.ExportTaskView
export type PrivacyView = app.PrivacyView
export type DestinationChoice = app.ExportDestinationChoice

export function privacySettings(sessionId: string): Promise<PrivacyView> {
  return call(() => bindings.PrivacySettings({ sessionId }))
}

export function addPrivateFolder(sessionId: string, folderId: string, expectedRevision: string): Promise<PrivacyView> {
  return call(() => bindings.AddPrivateFolder({ sessionId, folderId, expectedRevision } as app.AddPrivateFolderRequest))
}

export function removePrivateFolder(sessionId: string, path: string, expectedRevision: string): Promise<PrivacyView> {
  return call(() => bindings.RemovePrivateFolder({ sessionId, path, expectedRevision } as app.RemovePrivateFolderRequest))
}

export function rebindPrivateFolder(sessionId: string, path: string, expectedRevision: string): Promise<PrivacyView> {
  return call(() => bindings.RebindPrivateFolder({ sessionId, path, expectedRevision } as app.RebindPrivateFolderRequest))
}

export function resetPrivacy(sessionId: string, confirm: boolean): Promise<PrivacyView> {
  return call(() => bindings.ResetPrivacy({ sessionId, confirm } as app.ResetPrivacyRequest))
}

export function chooseNoteExportDestination(sessionId: string, fileId: string, format: string): Promise<DestinationChoice> {
  return call(() => bindings.ChooseNoteExportDestination({ sessionId, fileId, format } as app.NoteExportDestinationRequest))
}

export function chooseSiteExportDestination(sessionId: string): Promise<DestinationChoice> {
  return call(() => bindings.ChooseSiteExportDestination({ sessionId }))
}

export function beginNoteExport(request: app.ExportNoteRequest): Promise<ExportTaskView> {
  return call(() => bindings.BeginNoteExport(request))
}

export function beginSiteExport(request: app.ExportSiteRequest): Promise<ExportTaskView> {
  return call(() => bindings.BeginSiteExport(request))
}

export function exportTaskStatus(sessionId: string, taskId: string): Promise<ExportTaskView> {
  return call(() => bindings.ExportTaskStatus({ sessionId, taskId } as app.ExportTaskRequest))
}

export function cancelExportTask(sessionId: string, taskId: string): Promise<unknown> {
  return call(() => bindings.CancelExportTask({ sessionId, taskId } as app.ExportTaskRequest))
}

export function retryExportPlan(sessionId: string, planId: string): Promise<ExportTaskView> {
  return call(() => bindings.RetryExportPlan({ sessionId, planId } as app.ExportPlanRequest))
}

export function skipExportIssues(sessionId: string, planId: string, issueIds: string[]): Promise<ExportPlan> {
  return call(() => bindings.SkipExportIssues({ sessionId, planId, issueIds } as app.ExportSkipRequest))
}

export function confirmExportPlan(sessionId: string, planId: string): Promise<ExportTaskView> {
  return call(() => bindings.ConfirmExportPlan({ sessionId, planId } as app.ExportPlanRequest))
}
