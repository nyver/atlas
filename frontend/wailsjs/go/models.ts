export namespace app {
	
	export class AcknowledgeCaptureRequest {
	    sessionId: string;
	    seq: number;
	
	    static createFrom(source: any = {}) {
	        return new AcknowledgeCaptureRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.seq = source["seq"];
	    }
	}
	export class AddPrivateFolderRequest {
	    sessionId: string;
	    folderId: string;
	    expectedRevision: string;
	
	    static createFrom(source: any = {}) {
	        return new AddPrivateFolderRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.folderId = source["folderId"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class AnswerEditOperationsRequest {
	    sessionId: string;
	    requestId: string;
	
	    static createFrom(source: any = {}) {
	        return new AnswerEditOperationsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	    }
	}
	export class AnswerRequest {
	    sessionId: string;
	    requestId: string;
	
	    static createFrom(source: any = {}) {
	        return new AnswerRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	    }
	}
	export class AnswerStarted {
	    requestId: string;
	    chatId?: string;
	    title?: string;
	    ordinal?: number;
	
	    static createFrom(source: any = {}) {
	        return new AnswerStarted(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestId = source["requestId"];
	        this.chatId = source["chatId"];
	        this.title = source["title"];
	        this.ordinal = source["ordinal"];
	    }
	}
	export class ApplyEditRequest {
	    sessionId: string;
	    requestId: string;
	    confirmationId?: string;
	    paths: string[];
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new ApplyEditRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.confirmationId = source["confirmationId"];
	        this.paths = source["paths"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AssetRequest {
	    sessionId: string;
	    fileId: string;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new AssetRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	    }
	}
	export class AttachmentImportRequest {
	    sessionId: string;
	    fromId: string;
	    operationId: string;
	    sourceName?: string;
	    base64?: string;
	    pickedId?: string;
	    expectedNoteRevision?: string;
	    confirmed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentImportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.operationId = source["operationId"];
	        this.sourceName = source["sourceName"];
	        this.base64 = source["base64"];
	        this.pickedId = source["pickedId"];
	        this.expectedNoteRevision = source["expectedNoteRevision"];
	        this.confirmed = source["confirmed"];
	    }
	}
	export class AttachmentImportResponse {
	    cancelled: boolean;
	    attachment?: vault.Attachment;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentImportResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.attachment = this.convertValues(source["attachment"], vault.Attachment);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttachmentPageItem {
	    type: string;
	    path: string;
	    expectedPath?: string;
	    kind?: string;
	    revision?: string;
	    used: boolean;
	    unused?: boolean;
	    ambiguous?: boolean;
	    usages: vault.AttachmentUsage[];
	
	    static createFrom(source: any = {}) {
	        return new AttachmentPageItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.path = source["path"];
	        this.expectedPath = source["expectedPath"];
	        this.kind = source["kind"];
	        this.revision = source["revision"];
	        this.used = source["used"];
	        this.unused = source["unused"];
	        this.ambiguous = source["ambiguous"];
	        this.usages = this.convertValues(source["usages"], vault.AttachmentUsage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttachmentPage {
	    jobId: string;
	    kind: string;
	    items: AttachmentPageItem[];
	    nextCursor: string;
	    partial: boolean;
	    stale: boolean;
	    folders: string[];
	    buffers: number;
	    scannedNotes: number;
	    scannedFiles: number;
	    skipped: vault.AttachmentSkip[];
	
	    static createFrom(source: any = {}) {
	        return new AttachmentPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.jobId = source["jobId"];
	        this.kind = source["kind"];
	        this.items = this.convertValues(source["items"], AttachmentPageItem);
	        this.nextCursor = source["nextCursor"];
	        this.partial = source["partial"];
	        this.stale = source["stale"];
	        this.folders = source["folders"];
	        this.buffers = source["buffers"];
	        this.scannedNotes = source["scannedNotes"];
	        this.scannedFiles = source["scannedFiles"];
	        this.skipped = this.convertValues(source["skipped"], vault.AttachmentSkip);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class AttachmentPageRequest {
	    sessionId: string;
	    jobId: string;
	    kind: string;
	    cursor: string;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentPageRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.kind = source["kind"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	    }
	}
	export class AttachmentPrepareRequest {
	    sessionId: string;
	    fromId: string;
	    operationId: string;
	    sourceName?: string;
	    pickedId?: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentPrepareRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.operationId = source["operationId"];
	        this.sourceName = source["sourceName"];
	        this.pickedId = source["pickedId"];
	    }
	}
	export class AttachmentScanRequest {
	    sessionId: string;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new AttachmentScanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttachmentScanStatus {
	    jobId: string;
	    state: string;
	    running: boolean;
	    available: boolean;
	    stale: boolean;
	    partial: boolean;
	    phase?: string;
	    scannedNotes: number;
	    scannedFiles: number;
	    buffers: number;
	    seq: number;
	    code?: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentScanStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.jobId = source["jobId"];
	        this.state = source["state"];
	        this.running = source["running"];
	        this.available = source["available"];
	        this.stale = source["stale"];
	        this.partial = source["partial"];
	        this.phase = source["phase"];
	        this.scannedNotes = source["scannedNotes"];
	        this.scannedFiles = source["scannedFiles"];
	        this.buffers = source["buffers"];
	        this.seq = source["seq"];
	        this.code = source["code"];
	    }
	}
	export class AttachmentSettingsPreview {
	    example: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentSettingsPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.example = source["example"];
	    }
	}
	export class AttachmentSettingsPreviewRequest {
	    sessionId: string;
	    folder: string;
	    template: string;
	    sourceName?: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentSettingsPreviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.folder = source["folder"];
	        this.template = source["template"];
	        this.sourceName = source["sourceName"];
	    }
	}
	export class AttachmentSettingsRequest {
	    sessionId: string;
	    folder: string;
	    template: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentSettingsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.folder = source["folder"];
	        this.template = source["template"];
	    }
	}
	export class AttachmentSettingsView {
	    settings: vault.AttachmentSettings;
	    example: string;
	    defaults: vault.AttachmentSettings;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentSettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.settings = this.convertValues(source["settings"], vault.AttachmentSettings);
	        this.example = source["example"];
	        this.defaults = this.convertValues(source["defaults"], vault.AttachmentSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AutoCommitBatchStatus {
	    pending: boolean;
	    paths: string[];
	    operationId?: string;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new AutoCommitBatchStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pending = source["pending"];
	        this.paths = source["paths"];
	        this.operationId = source["operationId"];
	        this.path = source["path"];
	    }
	}
	export class Failure {
	    code: string;
	    message: string;
	    retryable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Failure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.retryable = source["retryable"];
	    }
	}
	export class AutoCommitStatus {
	    status: string;
	    oid?: string;
	    staged?: boolean;
	    failure?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new AutoCommitStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.oid = source["oid"];
	        this.staged = source["staged"];
	        this.failure = this.convertValues(source["failure"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AutoSaveSettingsRequest {
	    sessionId: string;
	    enabled: boolean;
	    delaySeconds: number;
	
	    static createFrom(source: any = {}) {
	        return new AutoSaveSettingsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.enabled = source["enabled"];
	        this.delaySeconds = source["delaySeconds"];
	    }
	}
	export class Backlink {
	    path: string;
	    label: string;
	    target: string;
	    relation: string;
	    line: number;
	    state: string;
	    revision: string;
	    snippet: string;
	    wiki: boolean;
	    fileId: string;
	
	    static createFrom(source: any = {}) {
	        return new Backlink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.label = source["label"];
	        this.target = source["target"];
	        this.relation = source["relation"];
	        this.line = source["line"];
	        this.state = source["state"];
	        this.revision = source["revision"];
	        this.snippet = source["snippet"];
	        this.wiki = source["wiki"];
	        this.fileId = source["fileId"];
	    }
	}
	export class BasesCellRequest {
	    sessionId: string;
	    operationId: string;
	    query: string;
	    fileId: string;
	    expectedRevision: string;
	    key: string;
	    kind: string;
	    value: string;
	    auto?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BasesCellRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.query = source["query"];
	        this.fileId = source["fileId"];
	        this.expectedRevision = source["expectedRevision"];
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.value = source["value"];
	        this.auto = source["auto"];
	    }
	}
	export class BasesKeysRequest {
	    sessionId: string;
	    folder: string;
	
	    static createFrom(source: any = {}) {
	        return new BasesKeysRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.folder = source["folder"];
	    }
	}
	export class BasesPageRequest {
	    sessionId: string;
	    requestId?: string;
	    query?: string;
	    definition?: bases.Definition;
	    cursor?: string;
	    month?: string;
	
	    static createFrom(source: any = {}) {
	        return new BasesPageRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.query = source["query"];
	        this.definition = this.convertValues(source["definition"], bases.Definition);
	        this.cursor = source["cursor"];
	        this.month = source["month"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BasesPageResponse {
	    view: bases.View;
	    columns: bases.ColumnMeta[];
	    rows: bases.OutputRow[];
	    groups?: bases.Group[];
	    totals?: bases.TotalResult[];
	    diagnostics: bases.Diagnostic[];
	    issueCount: number;
	    totalRows: number;
	    hasMore?: boolean;
	    nextOffset?: number;
	    nextCursor?: string;
	    kanban?: bases.KanbanColumn[];
	    calendar?: bases.CalendarPage;
	    target?: string;
	    cursorKind?: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BasesPageResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.view = this.convertValues(source["view"], bases.View);
	        this.columns = this.convertValues(source["columns"], bases.ColumnMeta);
	        this.rows = this.convertValues(source["rows"], bases.OutputRow);
	        this.groups = this.convertValues(source["groups"], bases.Group);
	        this.totals = this.convertValues(source["totals"], bases.TotalResult);
	        this.diagnostics = this.convertValues(source["diagnostics"], bases.Diagnostic);
	        this.issueCount = source["issueCount"];
	        this.totalRows = source["totalRows"];
	        this.hasMore = source["hasMore"];
	        this.nextOffset = source["nextOffset"];
	        this.nextCursor = source["nextCursor"];
	        this.kanban = this.convertValues(source["kanban"], bases.KanbanColumn);
	        this.calendar = this.convertValues(source["calendar"], bases.CalendarPage);
	        this.target = source["target"];
	        this.cursorKind = source["cursorKind"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BasesParseRequest {
	    text?: string;
	    definition?: bases.Definition;
	
	    static createFrom(source: any = {}) {
	        return new BasesParseRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.definition = this.convertValues(source["definition"], bases.Definition);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BasesParseResponse {
	    definition: bases.Definition;
	    text: string;
	    columns: bases.ColumnMeta[];
	    view: bases.View;
	
	    static createFrom(source: any = {}) {
	        return new BasesParseResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.definition = this.convertValues(source["definition"], bases.Definition);
	        this.text = source["text"];
	        this.columns = this.convertValues(source["columns"], bases.ColumnMeta);
	        this.view = this.convertValues(source["view"], bases.View);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BookmarkAddRequest {
	    sessionId: string;
	    fileId: string;
	    kind: string;
	    line: number;
	    expectedRevision?: string;
	
	    static createFrom(source: any = {}) {
	        return new BookmarkAddRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.kind = source["kind"];
	        this.line = source["line"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class BookmarkRebindRequest {
	    sessionId: string;
	    id: string;
	    fileId: string;
	    kind: string;
	    line: number;
	    expectedRevision?: string;
	
	    static createFrom(source: any = {}) {
	        return new BookmarkRebindRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.id = source["id"];
	        this.fileId = source["fileId"];
	        this.kind = source["kind"];
	        this.line = source["line"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class BookmarkRemoveRequest {
	    sessionId: string;
	    id: string;
	    expectedRevision?: string;
	
	    static createFrom(source: any = {}) {
	        return new BookmarkRemoveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.id = source["id"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class CaptureCallSnapshot {
	    pending: boolean;
	    sessionId?: string;
	    seq?: number;
	
	    static createFrom(source: any = {}) {
	        return new CaptureCallSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.pending = source["pending"];
	        this.sessionId = source["sessionId"];
	        this.seq = source["seq"];
	    }
	}
	export class CapturePrepareRequest {
	    sessionId: string;
	    operationId: string;
	    destination: string;
	
	    static createFrom(source: any = {}) {
	        return new CapturePrepareRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.destination = source["destination"];
	    }
	}
	export class CaptureRequest {
	    sessionId: string;
	    operationId: string;
	    destination: string;
	    text: string;
	    normalizeEol?: string;
	
	    static createFrom(source: any = {}) {
	        return new CaptureRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.destination = source["destination"];
	        this.text = source["text"];
	        this.normalizeEol = source["normalizeEol"];
	    }
	}
	export class ChangeRangeRequest {
	    sessionId: string;
	    jobId: string;
	    fromCommit: string;
	    toCommit: string;
	
	    static createFrom(source: any = {}) {
	        return new ChangeRangeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.fromCommit = source["fromCommit"];
	        this.toCommit = source["toCommit"];
	    }
	}
	export class ChatExchangesRequest {
	    sessionId: string;
	    chatId: string;
	    cursor: string;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatExchangesRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.chatId = source["chatId"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	    }
	}
	export class ChatExportRequest {
	    sessionId: string;
	    exportId: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatExportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.exportId = source["exportId"];
	    }
	}
	export class ChatFeedbackRequest {
	    sessionId: string;
	    requestId: string;
	    sourceId?: string;
	    active: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatFeedbackRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.sourceId = source["sourceId"];
	        this.active = source["active"];
	    }
	}
	export class ChatListRequest {
	    sessionId: string;
	    cursor: string;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatListRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	    }
	}
	export class ChatPinRequest {
	    sessionId: string;
	    chatId: string;
	    pinned: boolean;
	    version: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatPinRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.chatId = source["chatId"];
	        this.pinned = source["pinned"];
	        this.version = source["version"];
	    }
	}
	export class ChatRenameRequest {
	    sessionId: string;
	    chatId: string;
	    title: string;
	    version: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatRenameRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.chatId = source["chatId"];
	        this.title = source["title"];
	        this.version = source["version"];
	    }
	}
	export class ChatRequest {
	    sessionId: string;
	    chatId: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.chatId = source["chatId"];
	    }
	}
	export class ChatSearchRequest {
	    sessionId: string;
	    query: string;
	    cursor: string;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatSearchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.query = source["query"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	    }
	}
	export class ChatVerifyJobRequest {
	    sessionId: string;
	    jobId: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatVerifyJobRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	    }
	}
	export class ChatVerifyRequest {
	    sessionId: string;
	    chatId: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatVerifyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.chatId = source["chatId"];
	    }
	}
	export class ChooseRequest {
	    rebind: boolean;
	    resetProfiles: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChooseRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rebind = source["rebind"];
	        this.resetProfiles = source["resetProfiles"];
	    }
	}
	export class CitationRequest {
	    sessionId: string;
	    requestId: string;
	    sourceId: string;
	
	    static createFrom(source: any = {}) {
	        return new CitationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.sourceId = source["sourceId"];
	    }
	}
	export class CitationResponse {
	    source: assistant.Source;
	    state: string;
	    currentRevision: string;
	    line: number;
	    column: number;
	    endLine: number;
	    endColumn: number;
	    fileId: string;
	
	    static createFrom(source: any = {}) {
	        return new CitationResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = this.convertValues(source["source"], assistant.Source);
	        this.state = source["state"];
	        this.currentRevision = source["currentRevision"];
	        this.line = source["line"];
	        this.column = source["column"];
	        this.endLine = source["endLine"];
	        this.endColumn = source["endColumn"];
	        this.fileId = source["fileId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CollectionItem {
	    fileId: string;
	    path: string;
	    title: string;
	    revision: string;
	    available: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CollectionItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.available = source["available"];
	    }
	}
	export class CollectionPage {
	    items: CollectionItem[];
	    nextCursor: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CollectionPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], CollectionItem);
	        this.nextCursor = source["nextCursor"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CollectionRequest {
	    sessionId: string;
	    requestId?: string;
	    cursor: string;
	
	    static createFrom(source: any = {}) {
	        return new CollectionRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.cursor = source["cursor"];
	    }
	}
	export class ContinuityPlanRequest {
	    sessionId: string;
	    planId: string;
	    digest: string;
	    continuityDigest?: string;
	
	    static createFrom(source: any = {}) {
	        return new ContinuityPlanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.digest = source["digest"];
	        this.continuityDigest = source["continuityDigest"];
	    }
	}
	export class CopyNodeRequest {
	    sessionId: string;
	    nodeId: string;
	    targetDirId: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new CopyNodeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.targetDirId = source["targetDirId"];
	        this.operationId = source["operationId"];
	    }
	}
	export class CopyRequest {
	    sessionId: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new CopyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.text = source["text"];
	    }
	}
	export class CreateRequest {
	    sessionId: string;
	    parentId: string;
	    name: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new CreateRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.parentId = source["parentId"];
	        this.name = source["name"];
	        this.operationId = source["operationId"];
	    }
	}
	export class DeleteNodeRequest {
	    sessionId: string;
	    nodeId: string;
	    operationId: string;
	    permanent?: boolean;
	    planId?: string;
	    acceptRisk?: boolean;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new DeleteNodeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.operationId = source["operationId"];
	        this.permanent = source["permanent"];
	        this.planId = source["planId"];
	        this.acceptRisk = source["acceptRisk"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DeleteSearchRequest {
	    sessionId: string;
	    revision: string;
	    id: string;
	
	    static createFrom(source: any = {}) {
	        return new DeleteSearchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.revision = source["revision"];
	        this.id = source["id"];
	    }
	}
	export class DiagnosticAssistant {
	    available: boolean;
	    state: string;
	    chats: number;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticAssistant(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.state = source["state"];
	        this.chats = source["chats"];
	    }
	}
	export class DiagnosticEngine {
	    name: string;
	    version?: string;
	    state: string;
	    source?: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticEngine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.state = source["state"];
	        this.source = source["source"];
	    }
	}
	export class DiagnosticReport {
	    id: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.text = source["text"];
	    }
	}
	export class DiagnosticRequest {
	    sessionId: string;
	    includePaths: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.includePaths = source["includePaths"];
	    }
	}
	export class DiagnosticSaveRequest {
	    sessionId: string;
	    id: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticSaveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.id = source["id"];
	    }
	}
	export class DiagnosticSnapshot {
	    application: string;
	    engines: DiagnosticEngine[];
	    index: index.Diagnostics;
	    assistant: DiagnosticAssistant;
	    cacheBytes: number;
	    renderPending: number;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.application = source["application"];
	        this.engines = this.convertValues(source["engines"], DiagnosticEngine);
	        this.index = this.convertValues(source["index"], index.Diagnostics);
	        this.assistant = this.convertValues(source["assistant"], DiagnosticAssistant);
	        this.cacheBytes = source["cacheBytes"];
	        this.renderPending = source["renderPending"];
	        this.warnings = source["warnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DictionaryWordRequest {
	    sessionId: string;
	    word: string;
	    expectedRevision?: string;
	
	    static createFrom(source: any = {}) {
	        return new DictionaryWordRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.word = source["word"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class DiscardRequest {
	    sessionId: string;
	    fileId: string;
	    editSeq: number;
	
	    static createFrom(source: any = {}) {
	        return new DiscardRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.editSeq = source["editSeq"];
	    }
	}
	export class Done {
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Done(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	    }
	}
	export class DuplicateNodeRequest {
	    sessionId: string;
	    nodeId: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new DuplicateNodeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.operationId = source["operationId"];
	    }
	}
	export class EditApplyResult {
	    path: string;
	    fileId?: string;
	    status: string;
	    revision?: string;
	    operationId?: string;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new EditApplyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.fileId = source["fileId"];
	        this.status = source["status"];
	        this.revision = source["revision"];
	        this.operationId = source["operationId"];
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EditUndoCancelRequest {
	    sessionId: string;
	    previewId: string;
	
	    static createFrom(source: any = {}) {
	        return new EditUndoCancelRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.previewId = source["previewId"];
	    }
	}
	export class EditUndoPreviewRequest {
	    sessionId: string;
	    operationId: string;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new EditUndoPreviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EditUndoRequest {
	    sessionId: string;
	    operationId: string;
	    previewId: string;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new EditUndoRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.previewId = source["previewId"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EditorWindowInfo {
	    windowId: string;
	    sessionId: string;
	    documentId: string;
	    fileId: string;
	    path: string;
	    title: string;
	    revision: string;
	    editSeq: number;
	    readOnly: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EditorWindowInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.sessionId = source["sessionId"];
	        this.documentId = source["documentId"];
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.readOnly = source["readOnly"];
	    }
	}
	export class EditorWindowInputRequest {
	    sessionId: string;
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new EditorWindowInputRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.reason = source["reason"];
	    }
	}
	export class EditorWindowPush {
	    sessionId: string;
	    windowId: string;
	    documentId: string;
	    snapshot: editorwindow.Snapshot;
	
	    static createFrom(source: any = {}) {
	        return new EditorWindowPush(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.snapshot = this.convertValues(source["snapshot"], editorwindow.Snapshot);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EditorWindowReply {
	    sessionId: string;
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    ack?: editorwindow.Ack;
	    snapshot?: editorwindow.Snapshot;
	    saveResult?: editorwindow.SaveResult;
	
	    static createFrom(source: any = {}) {
	        return new EditorWindowReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.ack = this.convertValues(source["ack"], editorwindow.Ack);
	        this.snapshot = this.convertValues(source["snapshot"], editorwindow.Snapshot);
	        this.saveResult = this.convertValues(source["saveResult"], editorwindow.SaveResult);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EditorWindowRequest {
	    sessionId: string;
	    windowId: string;
	
	    static createFrom(source: any = {}) {
	        return new EditorWindowRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.windowId = source["windowId"];
	    }
	}
	export class ExportDestinationChoice {
	    cancelled: boolean;
	    destinationId?: string;
	    path?: string;
	    name?: string;
	    directory?: string;
	
	    static createFrom(source: any = {}) {
	        return new ExportDestinationChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.destinationId = source["destinationId"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.directory = source["directory"];
	    }
	}
	export class ExportNoteRequest {
	    sessionId: string;
	    fileId: string;
	    format: string;
	    destinationId?: string;
	    dirty: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ExportNoteRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.format = source["format"];
	        this.destinationId = source["destinationId"];
	        this.dirty = source["dirty"];
	    }
	}
	export class ExportPlanRequest {
	    sessionId: string;
	    planId: string;
	
	    static createFrom(source: any = {}) {
	        return new ExportPlanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	    }
	}
	export class ExportSiteRequest {
	    sessionId: string;
	    root: boolean;
	    includeDirIds: string[];
	    excludeDirIds: string[];
	    includeNoteIds: string[];
	    excludeNoteIds: string[];
	    destinationId: string;
	
	    static createFrom(source: any = {}) {
	        return new ExportSiteRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.root = source["root"];
	        this.includeDirIds = source["includeDirIds"];
	        this.excludeDirIds = source["excludeDirIds"];
	        this.includeNoteIds = source["includeNoteIds"];
	        this.excludeNoteIds = source["excludeNoteIds"];
	        this.destinationId = source["destinationId"];
	    }
	}
	export class ExportSkipRequest {
	    sessionId: string;
	    planId: string;
	    issueIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new ExportSkipRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.issueIds = source["issueIds"];
	    }
	}
	export class ExportTaskRequest {
	    sessionId: string;
	    taskId: string;
	
	    static createFrom(source: any = {}) {
	        return new ExportTaskRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.taskId = source["taskId"];
	    }
	}
	export class ExportTaskView {
	    id: string;
	    kind: string;
	    state: string;
	    phase: string;
	    done: number;
	    total: number;
	    message: string;
	    plan?: exporter.Plan;
	    result?: exporter.WriteResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new ExportTaskView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.state = source["state"];
	        this.phase = source["phase"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.message = source["message"];
	        this.plan = this.convertValues(source["plan"], exporter.Plan);
	        this.result = this.convertValues(source["result"], exporter.WriteResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class FavoriteRequest {
	    sessionId: string;
	    revision: string;
	    fileId?: string;
	    path?: string;
	    favorite: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FavoriteRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.revision = source["revision"];
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.favorite = source["favorite"];
	    }
	}
	export class FileRequest {
	    sessionId: string;
	    fileId: string;
	
	    static createFrom(source: any = {}) {
	        return new FileRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	    }
	}
	export class ForgetPreview {
	    vaultId: string;
	    name: string;
	    drafts: string[];
	    recovery: string[];
	    historyEvents: number;
	    historyBytes: number;
	    assistantHistory: boolean;
	    gitMergeCopies: number;
	    unreadable: number;
	    forgetPending: boolean;
	    filesRemain: boolean;
	    confirmationId: string;
	    credentialsRemain: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ForgetPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vaultId = source["vaultId"];
	        this.name = source["name"];
	        this.drafts = source["drafts"];
	        this.recovery = source["recovery"];
	        this.historyEvents = source["historyEvents"];
	        this.historyBytes = source["historyBytes"];
	        this.assistantHistory = source["assistantHistory"];
	        this.gitMergeCopies = source["gitMergeCopies"];
	        this.unreadable = source["unreadable"];
	        this.forgetPending = source["forgetPending"];
	        this.filesRemain = source["filesRemain"];
	        this.confirmationId = source["confirmationId"];
	        this.credentialsRemain = source["credentialsRemain"];
	    }
	}
	export class ForgetRequest {
	    vaultId: string;
	    confirmationId: string;
	
	    static createFrom(source: any = {}) {
	        return new ForgetRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vaultId = source["vaultId"];
	        this.confirmationId = source["confirmationId"];
	    }
	}
	export class GenerateConfirmRequest {
	    sessionId: string;
	    requestId: string;
	    parentId: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new GenerateConfirmRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.parentId = source["parentId"];
	        this.name = source["name"];
	    }
	}
	export class GenerateConfirmResponse {
	    node: vault.Node;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new GenerateConfirmResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = this.convertValues(source["node"], vault.Node);
	        this.revision = source["revision"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class GitAutoCommitRequest {
	    sessionId: string;
	    jobId: string;
	    enabled: boolean;
	    all: boolean;
	    template: string;
	
	    static createFrom(source: any = {}) {
	        return new GitAutoCommitRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.enabled = source["enabled"];
	        this.all = source["all"];
	        this.template = source["template"];
	    }
	}
	export class GitCommitRequest {
	    sessionId: string;
	    jobId: string;
	    snapshotId: string;
	    changeIds: string[];
	    message: string;
	    dirtyIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new GitCommitRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.snapshotId = source["snapshotId"];
	        this.changeIds = source["changeIds"];
	        this.message = source["message"];
	        this.dirtyIds = source["dirtyIds"];
	    }
	}
	export class GitConfirmMergeRequest {
	    sessionId: string;
	    jobId: string;
	    planId: string;
	    generation: number;
	    dirtyIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new GitConfirmMergeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.planId = source["planId"];
	        this.generation = source["generation"];
	        this.dirtyIds = source["dirtyIds"];
	    }
	}
	export class GitDescribeSyncRequest {
	    sessionId: string;
	    jobId: string;
	    action: string;
	
	    static createFrom(source: any = {}) {
	        return new GitDescribeSyncRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.action = source["action"];
	    }
	}
	export class GitDiagnoseSyncRequest {
	    sessionId: string;
	    jobId: string;
	    action: string;
	    remote: string;
	    target: string;
	
	    static createFrom(source: any = {}) {
	        return new GitDiagnoseSyncRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.action = source["action"];
	        this.remote = source["remote"];
	        this.target = source["target"];
	    }
	}
	export class GitDiffRequest {
	    sessionId: string;
	    jobId: string;
	    snapshotId: string;
	    changeId: string;
	    side: string;
	
	    static createFrom(source: any = {}) {
	        return new GitDiffRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.snapshotId = source["snapshotId"];
	        this.changeId = source["changeId"];
	        this.side = source["side"];
	    }
	}
	export class GitHistoryRequest {
	    sessionId: string;
	    jobId: string;
	    fileId: string;
	    cursor: string;
	
	    static createFrom(source: any = {}) {
	        return new GitHistoryRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.fileId = source["fileId"];
	        this.cursor = source["cursor"];
	    }
	}
	export class GitInitRequest {
	    sessionId: string;
	    jobId: string;
	    root: string;
	    branch: string;
	
	    static createFrom(source: any = {}) {
	        return new GitInitRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.root = source["root"];
	        this.branch = source["branch"];
	    }
	}
	export class GitPlanRequest {
	    sessionId: string;
	    jobId: string;
	    planId: string;
	    dirtyIds: string[];
	    action: string;
	
	    static createFrom(source: any = {}) {
	        return new GitPlanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.planId = source["planId"];
	        this.dirtyIds = source["dirtyIds"];
	        this.action = source["action"];
	    }
	}
	export class GitPrepareMergeRequest {
	    sessionId: string;
	    jobId: string;
	    dirtyIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new GitPrepareMergeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.dirtyIds = source["dirtyIds"];
	    }
	}
	export class GitRemoteRequest {
	    sessionId: string;
	    jobId: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new GitRemoteRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.enabled = source["enabled"];
	    }
	}
	export class GitRestoreMergeBackupRequest {
	    sessionId: string;
	    jobId: string;
	    operationId: string;
	    entryId: string;
	    dirId?: string;
	
	    static createFrom(source: any = {}) {
	        return new GitRestoreMergeBackupRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.operationId = source["operationId"];
	        this.entryId = source["entryId"];
	        this.dirId = source["dirId"];
	    }
	}
	export class GitResumeMergeRequest {
	    sessionId: string;
	    jobId: string;
	    operationId: string;
	    action: string;
	    dirtyIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new GitResumeMergeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.operationId = source["operationId"];
	        this.action = source["action"];
	        this.dirtyIds = source["dirtyIds"];
	    }
	}
	export class GitSelectMergeBlockRequest {
	    sessionId: string;
	    jobId: string;
	    planId: string;
	    fileId: string;
	    blockId: string;
	    side: string;
	
	    static createFrom(source: any = {}) {
	        return new GitSelectMergeBlockRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.planId = source["planId"];
	        this.fileId = source["fileId"];
	        this.blockId = source["blockId"];
	        this.side = source["side"];
	    }
	}
	export class GitShowRequest {
	    sessionId: string;
	    jobId: string;
	    commitId: string;
	    fileId: string;
	
	    static createFrom(source: any = {}) {
	        return new GitShowRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.commitId = source["commitId"];
	        this.fileId = source["fileId"];
	    }
	}
	export class GitTemplatePreview {
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new GitTemplatePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.message = source["message"];
	    }
	}
	export class GitTemplateRequest {
	    sessionId: string;
	    template: string;
	
	    static createFrom(source: any = {}) {
	        return new GitTemplateRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.template = source["template"];
	    }
	}
	export class GitTrustRequest {
	    sessionId: string;
	    jobId: string;
	    root: string;
	    trusted: boolean;
	
	    static createFrom(source: any = {}) {
	        return new GitTrustRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.root = source["root"];
	        this.trusted = source["trusted"];
	    }
	}
	export class GraphRequest {
	    sessionId: string;
	    requestId?: string;
	    scopeId: string;
	    centerId?: string;
	    depth?: number;
	    exactTag?: string;
	    relation?: string;
	
	    static createFrom(source: any = {}) {
	        return new GraphRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.scopeId = source["scopeId"];
	        this.centerId = source["centerId"];
	        this.depth = source["depth"];
	        this.exactTag = source["exactTag"];
	        this.relation = source["relation"];
	    }
	}
	export class OverviewEdge {
	    fromId: string;
	    toId: string;
	
	    static createFrom(source: any = {}) {
	        return new OverviewEdge(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fromId = source["fromId"];
	        this.toId = source["toId"];
	    }
	}
	export class OverviewNode {
	    fileId: string;
	    path: string;
	    title: string;
	
	    static createFrom(source: any = {}) {
	        return new OverviewNode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.title = source["title"];
	    }
	}
	export class GraphResponse {
	    nodes: OverviewNode[];
	    edges: OverviewEdge[];
	    limited: boolean;
	    partial: boolean;
	    generation: number;
	    centerId?: string;
	
	    static createFrom(source: any = {}) {
	        return new GraphResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodes = this.convertValues(source["nodes"], OverviewNode);
	        this.edges = this.convertValues(source["edges"], OverviewEdge);
	        this.limited = source["limited"];
	        this.partial = source["partial"];
	        this.generation = source["generation"];
	        this.centerId = source["centerId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HistoryCompareRequest {
	    sessionId: string;
	    fileId: string;
	    eventId: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryCompareRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.eventId = source["eventId"];
	    }
	}
	export class HistoryRestoreRequest {
	    sessionId: string;
	    fileId: string;
	    eventId: string;
	    expectedRevision: string;
	    operationId: string;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new HistoryRestoreRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.eventId = source["eventId"];
	        this.expectedRevision = source["expectedRevision"];
	        this.operationId = source["operationId"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HotkeyStatus {
	    configured: string;
	    registered: boolean;
	    problem?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new HotkeyStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.registered = source["registered"];
	        this.problem = this.convertValues(source["problem"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ImportRequest {
	    sessionId: string;
	    fromId: string;
	    base64: string;
	    confirmed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ImportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.base64 = source["base64"];
	        this.confirmed = source["confirmed"];
	    }
	}
	export class ImportResponse {
	    cancelled: boolean;
	    attachment?: vault.Attachment;
	
	    static createFrom(source: any = {}) {
	        return new ImportResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.attachment = this.convertValues(source["attachment"], vault.Attachment);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class JobRequest {
	    sessionId: string;
	    jobId: string;
	
	    static createFrom(source: any = {}) {
	        return new JobRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	    }
	}
	export class LayoutRequest {
	    sessionId: string;
	    layout: vault.Layout;
	
	    static createFrom(source: any = {}) {
	        return new LayoutRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.layout = this.convertValues(source["layout"], vault.Layout);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LinkPreviewCandidate {
	    path: string;
	    line?: number;
	    revision?: string;
	
	    static createFrom(source: any = {}) {
	        return new LinkPreviewCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.line = source["line"];
	        this.revision = source["revision"];
	    }
	}
	export class LinkPreview {
	    state: string;
	    path?: string;
	    heading?: string;
	    headingLine?: number;
	    text?: string;
	    revision?: string;
	    modified?: boolean;
	    truncated?: boolean;
	    candidates?: LinkPreviewCandidate[];
	
	    static createFrom(source: any = {}) {
	        return new LinkPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.path = source["path"];
	        this.heading = source["heading"];
	        this.headingLine = source["headingLine"];
	        this.text = source["text"];
	        this.revision = source["revision"];
	        this.modified = source["modified"];
	        this.truncated = source["truncated"];
	        this.candidates = this.convertValues(source["candidates"], LinkPreviewCandidate);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class LinkPreviewRequest {
	    sessionId: string;
	    fromId: string;
	    target: string;
	    wiki?: boolean;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new LinkPreviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.target = source["target"];
	        this.wiki = source["wiki"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LinkRequest {
	    sessionId: string;
	    fromId: string;
	    target: string;
	
	    static createFrom(source: any = {}) {
	        return new LinkRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.target = source["target"];
	    }
	}
	export class LinkedTarget {
	    node: vault.Node;
	    line: number;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new LinkedTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = this.convertValues(source["node"], vault.Node);
	        this.line = source["line"];
	        this.revision = source["revision"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LinkedResponse {
	    state: string;
	    candidates: LinkedTarget[];
	
	    static createFrom(source: any = {}) {
	        return new LinkedResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.candidates = this.convertValues(source["candidates"], LinkedTarget);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ListRequest {
	    sessionId: string;
	    dirId: string;
	    cursor: string;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new ListRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.dirId = source["dirId"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	    }
	}
	export class MarkdownCheckRequest {
	    sessionId: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new MarkdownCheckRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.text = source["text"];
	    }
	}
	export class MentionItem {
	    fileId: string;
	    path: string;
	    revision: string;
	    snippet: string;
	    line: number;
	
	    static createFrom(source: any = {}) {
	        return new MentionItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.revision = source["revision"];
	        this.snippet = source["snippet"];
	        this.line = source["line"];
	    }
	}
	export class MentionPageResponse {
	    taskId: string;
	    state: string;
	    code?: string;
	    title: string;
	    targetRevision: string;
	    processed: number;
	    total: number;
	    partial: boolean;
	    limited: boolean;
	    generation: number;
	    items: MentionItem[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new MentionPageResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.state = source["state"];
	        this.code = source["code"];
	        this.title = source["title"];
	        this.targetRevision = source["targetRevision"];
	        this.processed = source["processed"];
	        this.total = source["total"];
	        this.partial = source["partial"];
	        this.limited = source["limited"];
	        this.generation = source["generation"];
	        this.items = this.convertValues(source["items"], MentionItem);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MentionSnapshotView {
	    taskId: string;
	    state: string;
	    code?: string;
	    title: string;
	    targetRevision: string;
	    processed: number;
	    total: number;
	    partial: boolean;
	    limited: boolean;
	    generation: number;
	
	    static createFrom(source: any = {}) {
	        return new MentionSnapshotView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.taskId = source["taskId"];
	        this.state = source["state"];
	        this.code = source["code"];
	        this.title = source["title"];
	        this.targetRevision = source["targetRevision"];
	        this.processed = source["processed"];
	        this.total = source["total"];
	        this.partial = source["partial"];
	        this.limited = source["limited"];
	        this.generation = source["generation"];
	    }
	}
	export class MentionsPageRequest {
	    sessionId: string;
	    taskId: string;
	    cursor: string;
	
	    static createFrom(source: any = {}) {
	        return new MentionsPageRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.taskId = source["taskId"];
	        this.cursor = source["cursor"];
	    }
	}
	export class MentionsStatusRequest {
	    sessionId: string;
	    taskId: string;
	
	    static createFrom(source: any = {}) {
	        return new MentionsStatusRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.taskId = source["taskId"];
	    }
	}
	export class ModelSecretRequest {
	    sessionId: string;
	    profileId: string;
	    secret: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelSecretRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.profileId = source["profileId"];
	        this.secret = source["secret"];
	    }
	}
	export class ModelSettingsRequest {
	    sessionId: string;
	    settings: assistant.Settings;
	
	    static createFrom(source: any = {}) {
	        return new ModelSettingsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.settings = this.convertValues(source["settings"], assistant.Settings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MoveNodeRequest {
	    sessionId: string;
	    nodeId: string;
	    targetDirId: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new MoveNodeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.targetDirId = source["targetDirId"];
	        this.operationId = source["operationId"];
	    }
	}
	export class MovePreviewRequest {
	    sessionId: string;
	    nodeId: string;
	    targetDirId: string;
	
	    static createFrom(source: any = {}) {
	        return new MovePreviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.targetDirId = source["targetDirId"];
	    }
	}
	export class NamedWorkspaceDeleteRequest {
	    sessionId: string;
	    name: string;
	    expectedRevision: string;
	
	    static createFrom(source: any = {}) {
	        return new NamedWorkspaceDeleteRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class NamedWorkspaceOpenRequest {
	    sessionId: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new NamedWorkspaceOpenRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	    }
	}
	export class NamedWorkspaceRenameRequest {
	    sessionId: string;
	    name: string;
	    newName: string;
	    expectedRevision: string;
	
	    static createFrom(source: any = {}) {
	        return new NamedWorkspaceRenameRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	        this.newName = source["newName"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class NamedWorkspaceSaveRequest {
	    sessionId: string;
	    name: string;
	    expectedRevision?: string;
	    layout: vault.Layout;
	
	    static createFrom(source: any = {}) {
	        return new NamedWorkspaceSaveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	        this.expectedRevision = source["expectedRevision"];
	        this.layout = this.convertValues(source["layout"], vault.Layout);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SavedSearchView {
	    id: string;
	    name: string;
	    query: string;
	    namesOnly: boolean;
	    exactTag?: string;
	    scopePath?: string;
	    scopeId?: string;
	    scopeAvailable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SavedSearchView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.query = source["query"];
	        this.namesOnly = source["namesOnly"];
	        this.exactTag = source["exactTag"];
	        this.scopePath = source["scopePath"];
	        this.scopeId = source["scopeId"];
	        this.scopeAvailable = source["scopeAvailable"];
	    }
	}
	export class NavigationView {
	    revision: string;
	    searches: SavedSearchView[];
	    favorites: string[];
	
	    static createFrom(source: any = {}) {
	        return new NavigationView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.revision = source["revision"];
	        this.searches = this.convertValues(source["searches"], SavedSearchView);
	        this.favorites = source["favorites"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NodeRequest {
	    sessionId: string;
	    nodeId: string;
	    permanent?: boolean;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new NodeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.permanent = source["permanent"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NoteDetailsRequest {
	    sessionId: string;
	    requestId?: string;
	    fileId: string;
	
	    static createFrom(source: any = {}) {
	        return new NoteDetailsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.fileId = source["fileId"];
	    }
	}
	export class NoteExportDestinationRequest {
	    sessionId: string;
	    fileId: string;
	    format: string;
	
	    static createFrom(source: any = {}) {
	        return new NoteExportDestinationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.format = source["format"];
	    }
	}
	export class NoteInfo {
	    properties: document.Properties;
	    headings: document.Heading[];
	    backlinks: Backlink[];
	    problems: index.LinkItem[];
	    revision: string;
	    tags: string[];
	    outgoing: index.LinkItem[];
	    incomingCursor: string;
	    outgoingCursor: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NoteInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.properties = this.convertValues(source["properties"], document.Properties);
	        this.headings = this.convertValues(source["headings"], document.Heading);
	        this.backlinks = this.convertValues(source["backlinks"], Backlink);
	        this.problems = this.convertValues(source["problems"], index.LinkItem);
	        this.revision = source["revision"];
	        this.tags = source["tags"];
	        this.outgoing = this.convertValues(source["outgoing"], index.LinkItem);
	        this.incomingCursor = source["incomingCursor"];
	        this.outgoingCursor = source["outgoingCursor"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NoteLinkRequest {
	    sessionId: string;
	    requestId?: string;
	    fileId: string;
	    revision: string;
	    cursor: string;
	    incoming: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NoteLinkRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	        this.cursor = source["cursor"];
	        this.incoming = source["incoming"];
	    }
	}
	export class NoteLinkResponse {
	    items: Backlink[];
	    nextCursor: string;
	    revision: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NoteLinkResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], Backlink);
	        this.nextCursor = source["nextCursor"];
	        this.revision = source["revision"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NotesSettingsRequest {
	    sessionId: string;
	    dailyMask: string;
	    dailyTemplate?: string;
	    captureDestination: string;
	    hotkey?: string;
	
	    static createFrom(source: any = {}) {
	        return new NotesSettingsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.dailyMask = source["dailyMask"];
	        this.dailyTemplate = source["dailyTemplate"];
	        this.captureDestination = source["captureDestination"];
	        this.hotkey = source["hotkey"];
	    }
	}
	export class NotesSettingsView {
	    settings: vault.NotesSettings;
	    hotkey: HotkeyStatus;
	
	    static createFrom(source: any = {}) {
	        return new NotesSettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.settings = this.convertValues(source["settings"], vault.NotesSettings);
	        this.hotkey = this.convertValues(source["hotkey"], HotkeyStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OpenEditorWindowRequest {
	    dirty: boolean;
	    sessionId: string;
	    fileId: string;
	    revision: string;
	    text: string;
	    editSeq: number;
	    x?: number;
	    y?: number;
	    width?: number;
	    height?: number;
	    maximized?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OpenEditorWindowRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dirty = source["dirty"];
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	        this.text = source["text"];
	        this.editSeq = source["editSeq"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.maximized = source["maximized"];
	    }
	}
	export class OpenIndexedRequest {
	    sessionId: string;
	    fileId: string;
	    revision: string;
	    query: string;
	    line: number;
	    namesOnly: boolean;
	    searchResult: boolean;
	    exactTag?: string;
	
	    static createFrom(source: any = {}) {
	        return new OpenIndexedRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	        this.query = source["query"];
	        this.line = source["line"];
	        this.namesOnly = source["namesOnly"];
	        this.searchResult = source["searchResult"];
	        this.exactTag = source["exactTag"];
	    }
	}
	export class OpenIndexedResponse {
	    node: vault.Node;
	    line: number;
	    changed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OpenIndexedResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = this.convertValues(source["node"], vault.Node);
	        this.line = source["line"];
	        this.changed = source["changed"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SessionInfo {
	    sessionId: string;
	    vaultId: string;
	    name: string;
	    rootId: string;
	    initialFileId: string;
	    fts5: boolean;
	    layout: vault.Layout;
	
	    static createFrom(source: any = {}) {
	        return new SessionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.vaultId = source["vaultId"];
	        this.name = source["name"];
	        this.rootId = source["rootId"];
	        this.initialFileId = source["initialFileId"];
	        this.fts5 = source["fts5"];
	        this.layout = this.convertValues(source["layout"], vault.Layout);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OpenResponse {
	    cancelled: boolean;
	    session?: SessionInfo;
	
	    static createFrom(source: any = {}) {
	        return new OpenResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.session = this.convertValues(source["session"], SessionInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OpenTodayRequest {
	    sessionId: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new OpenTodayRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	    }
	}
	export class OperationRequest {
	    sessionId: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new OperationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	    }
	}
	
	
	export class OverviewRequest {
	    sessionId: string;
	    requestId?: string;
	
	    static createFrom(source: any = {}) {
	        return new OverviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	    }
	}
	export class PDFInfoRequest {
	    sessionId: string;
	    fileId: string;
	
	    static createFrom(source: any = {}) {
	        return new PDFInfoRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	    }
	}
	export class PDFInfoResponse {
	    fileId: string;
	    path: string;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new PDFInfoResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.revision = source["revision"];
	    }
	}
	export class PDFRequest {
	    sessionId: string;
	    fileId: string;
	    revision: string;
	    page: number;
	    jobId: string;
	
	    static createFrom(source: any = {}) {
	        return new PDFRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	        this.page = source["page"];
	        this.jobId = source["jobId"];
	    }
	}
	export class PDFResponse {
	    jobId: string;
	    revision: string;
	    page: number;
	    pages: number;
	    asset?: vault.Asset;
	    diagnostic?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new PDFResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.jobId = source["jobId"];
	        this.revision = source["revision"];
	        this.page = source["page"];
	        this.pages = source["pages"];
	        this.asset = this.convertValues(source["asset"], vault.Asset);
	        this.diagnostic = this.convertValues(source["diagnostic"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PickedFile {
	    id: string;
	    name: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new PickedFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.size = source["size"];
	    }
	}
	export class PickFilesResponse {
	    cancelled: boolean;
	    items: PickedFile[];
	
	    static createFrom(source: any = {}) {
	        return new PickFilesResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cancelled = source["cancelled"];
	        this.items = this.convertValues(source["items"], PickedFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PreviewRequest {
	    sessionId: string;
	    fileId: string;
	    jobId: string;
	    engine: string;
	    source: string;
	    sourceHash: string;
	    revision: string;
	    firstLine: number;
	    editSeq: number;
	    theme: string;
	    scale: number;
	    dirty: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PreviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.jobId = source["jobId"];
	        this.engine = source["engine"];
	        this.source = source["source"];
	        this.sourceHash = source["sourceHash"];
	        this.revision = source["revision"];
	        this.firstLine = source["firstLine"];
	        this.editSeq = source["editSeq"];
	        this.theme = source["theme"];
	        this.scale = source["scale"];
	        this.dirty = source["dirty"];
	    }
	}
	export class PreviewResponse {
	    jobId: string;
	    sourceHash: string;
	    editSeq: number;
	    line: number;
	    asset?: vault.Asset;
	    diagnostic?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new PreviewResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.jobId = source["jobId"];
	        this.sourceHash = source["sourceHash"];
	        this.editSeq = source["editSeq"];
	        this.line = source["line"];
	        this.asset = this.convertValues(source["asset"], vault.Asset);
	        this.diagnostic = this.convertValues(source["diagnostic"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PrivacyView {
	    revision: string;
	    folders: vault.PrivacyEntry[];
	    needsReview: boolean;
	    configured: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PrivacyView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.revision = source["revision"];
	        this.folders = this.convertValues(source["folders"], vault.PrivacyEntry);
	        this.needsReview = source["needsReview"];
	        this.configured = source["configured"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProblemItemView {
	    linkId: string;
	    fileId: string;
	    path: string;
	    revision: string;
	    target: string;
	    label: string;
	    relation: string;
	    state: string;
	    snippet: string;
	    line: number;
	    wiki: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProblemItemView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.linkId = source["linkId"];
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.revision = source["revision"];
	        this.target = source["target"];
	        this.label = source["label"];
	        this.relation = source["relation"];
	        this.state = source["state"];
	        this.snippet = source["snippet"];
	        this.line = source["line"];
	        this.wiki = source["wiki"];
	    }
	}
	export class ProblemPage {
	    items: ProblemItemView[];
	    nextCursor: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProblemPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], ProblemItemView);
	        this.nextCursor = source["nextCursor"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProblemsRequest {
	    sessionId: string;
	    requestId?: string;
	    state?: string;
	    cursor: string;
	
	    static createFrom(source: any = {}) {
	        return new ProblemsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.state = source["state"];
	        this.cursor = source["cursor"];
	    }
	}
	export class PutDraftRequest {
	    sessionId: string;
	    fileId: string;
	    baseRevision: string;
	    text: string;
	    editSeq: number;
	
	    static createFrom(source: any = {}) {
	        return new PutDraftRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.baseRevision = source["baseRevision"];
	        this.text = source["text"];
	        this.editSeq = source["editSeq"];
	    }
	}
	export class QuestionPlanRequest {
	    sessionId: string;
	    planId: string;
	    digest: string;
	
	    static createFrom(source: any = {}) {
	        return new QuestionPlanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.digest = source["digest"];
	    }
	}
	export class QuestionRequest {
	    sessionId: string;
	    question: string;
	    scope: string;
	    scopeId: string;
	    overview: boolean;
	    selection?: assistant.Selection;
	    mode: string;
	    engine: string;
	    docType: string;
	    fromCommit: string;
	    toCommit: string;
	    commandId: string;
	    chatId?: string;
	    contextRequestIds?: string[];
	
	    static createFrom(source: any = {}) {
	        return new QuestionRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.question = source["question"];
	        this.scope = source["scope"];
	        this.scopeId = source["scopeId"];
	        this.overview = source["overview"];
	        this.selection = this.convertValues(source["selection"], assistant.Selection);
	        this.mode = source["mode"];
	        this.engine = source["engine"];
	        this.docType = source["docType"];
	        this.fromCommit = source["fromCommit"];
	        this.toCommit = source["toCommit"];
	        this.commandId = source["commandId"];
	        this.chatId = source["chatId"];
	        this.contextRequestIds = source["contextRequestIds"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RebindPrivateFolderRequest {
	    sessionId: string;
	    path: string;
	    expectedRevision: string;
	
	    static createFrom(source: any = {}) {
	        return new RebindPrivateFolderRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class RecentRequest {
	    vaultId: string;
	
	    static createFrom(source: any = {}) {
	        return new RecentRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vaultId = source["vaultId"];
	    }
	}
	export class RefactorApplyRequest {
	    sessionId: string;
	    planId: string;
	    exclude?: string[];
	
	    static createFrom(source: any = {}) {
	        return new RefactorApplyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.exclude = source["exclude"];
	    }
	}
	export class RefactorCreateView {
	    path: string;
	    content: string;
	    revision?: string;
	    state: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new RefactorCreateView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.content = source["content"];
	        this.revision = source["revision"];
	        this.state = source["state"];
	        this.reason = source["reason"];
	    }
	}
	export class RefactorDiffRequest {
	    sessionId: string;
	    planId: string;
	    path: string;
	    offset: number;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new RefactorDiffRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.path = source["path"];
	        this.offset = source["offset"];
	        this.limit = source["limit"];
	    }
	}
	export class RefactorFileView {
	    path: string;
	    revision: string;
	    state: string;
	    reason?: string;
	    editCount: number;
	
	    static createFrom(source: any = {}) {
	        return new RefactorFileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.revision = source["revision"];
	        this.state = source["state"];
	        this.reason = source["reason"];
	        this.editCount = source["editCount"];
	    }
	}
	export class RefactorFix {
	    sourcePath: string;
	    line: number;
	    raw: string;
	    wiki?: boolean;
	    relation?: string;
	    newTarget: string;
	
	    static createFrom(source: any = {}) {
	        return new RefactorFix(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	        this.line = source["line"];
	        this.raw = source["raw"];
	        this.wiki = source["wiki"];
	        this.relation = source["relation"];
	        this.newTarget = source["newTarget"];
	    }
	}
	export class RefactorPlanRequest {
	    sessionId: string;
	    planId: string;
	
	    static createFrom(source: any = {}) {
	        return new RefactorPlanRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	    }
	}
	export class RefactorPlanView {
	    planId: string;
	    operation: string;
	    files: RefactorFileView[];
	    create?: RefactorCreateView;
	    issues?: vault.RefactorIssue[];
	    targetDir?: string;
	    fileCount: number;
	    readyCount: number;
	    unavailableCount: number;
	    editCount: number;
	
	    static createFrom(source: any = {}) {
	        return new RefactorPlanView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.planId = source["planId"];
	        this.operation = source["operation"];
	        this.files = this.convertValues(source["files"], RefactorFileView);
	        this.create = this.convertValues(source["create"], RefactorCreateView);
	        this.issues = this.convertValues(source["issues"], vault.RefactorIssue);
	        this.targetDir = source["targetDir"];
	        this.fileCount = source["fileCount"];
	        this.readyCount = source["readyCount"];
	        this.unavailableCount = source["unavailableCount"];
	        this.editCount = source["editCount"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RefactorPreviewRequest {
	    sessionId: string;
	    operation: string;
	    pattern?: string;
	    replacement?: string;
	    oldTag?: string;
	    newTag?: string;
	    path?: string;
	    headingLine?: number;
	    oldHeading?: string;
	    newHeading?: string;
	    paths?: string[];
	    property?: string;
	    value?: string;
	    remove?: boolean;
	    fixes?: RefactorFix[];
	    nodeId?: string;
	    targetDirId?: string;
	    name?: string;
	    start?: number;
	    end?: number;
	    sources?: vault.MergeSource[];
	
	    static createFrom(source: any = {}) {
	        return new RefactorPreviewRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operation = source["operation"];
	        this.pattern = source["pattern"];
	        this.replacement = source["replacement"];
	        this.oldTag = source["oldTag"];
	        this.newTag = source["newTag"];
	        this.path = source["path"];
	        this.headingLine = source["headingLine"];
	        this.oldHeading = source["oldHeading"];
	        this.newHeading = source["newHeading"];
	        this.paths = source["paths"];
	        this.property = source["property"];
	        this.value = source["value"];
	        this.remove = source["remove"];
	        this.fixes = this.convertValues(source["fixes"], RefactorFix);
	        this.nodeId = source["nodeId"];
	        this.targetDirId = source["targetDirId"];
	        this.name = source["name"];
	        this.start = source["start"];
	        this.end = source["end"];
	        this.sources = this.convertValues(source["sources"], vault.MergeSource);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RefactorRecoveryRequest {
	    sessionId: string;
	    planId: string;
	    action: string;
	
	    static createFrom(source: any = {}) {
	        return new RefactorRecoveryRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.action = source["action"];
	    }
	}
	export class RefactorResumeRequest {
	    sessionId: string;
	    planId: string;
	    fromPath?: string;
	    exclude?: string[];
	
	    static createFrom(source: any = {}) {
	        return new RefactorResumeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.fromPath = source["fromPath"];
	        this.exclude = source["exclude"];
	    }
	}
	export class RefineQuestionRequest {
	    sessionId: string;
	    planId: string;
	    digest: string;
	    keepSourceIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new RefineQuestionRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.planId = source["planId"];
	        this.digest = source["digest"];
	        this.keepSourceIds = source["keepSourceIds"];
	    }
	}
	export class RemovePrivateFolderRequest {
	    sessionId: string;
	    path: string;
	    expectedRevision: string;
	
	    static createFrom(source: any = {}) {
	        return new RemovePrivateFolderRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	        this.expectedRevision = source["expectedRevision"];
	    }
	}
	export class RenameNodeRequest {
	    sessionId: string;
	    nodeId: string;
	    name: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new RenameNodeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.nodeId = source["nodeId"];
	        this.name = source["name"];
	        this.operationId = source["operationId"];
	    }
	}
	export class RendererModeRequest {
	    sessionId: string;
	    mode: string;
	
	    static createFrom(source: any = {}) {
	        return new RendererModeRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.mode = source["mode"];
	    }
	}
	export class RendererSettings {
	    java: string;
	    jar: string;
	    graphviz: string;
	    version: string;
	    unavailable: boolean;
	    mode: string;
	    javaVersion: string;
	    graphvizVersion: string;
	    available: boolean;
	    problem: string;
	
	    static createFrom(source: any = {}) {
	        return new RendererSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.java = source["java"];
	        this.jar = source["jar"];
	        this.graphviz = source["graphviz"];
	        this.version = source["version"];
	        this.unavailable = source["unavailable"];
	        this.mode = source["mode"];
	        this.javaVersion = source["javaVersion"];
	        this.graphvizVersion = source["graphvizVersion"];
	        this.available = source["available"];
	        this.problem = source["problem"];
	    }
	}
	export class ResetPrivacyRequest {
	    sessionId: string;
	    confirm: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ResetPrivacyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.confirm = source["confirm"];
	    }
	}
	export class ResolveDocumentRequest {
	    sessionId: string;
	    fromId: string;
	    target: string;
	    wiki: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ResolveDocumentRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.target = source["target"];
	        this.wiki = source["wiki"];
	    }
	}
	export class ResolveDraftRequest {
	    sessionId: string;
	    draftId: string;
	    checksum: string;
	
	    static createFrom(source: any = {}) {
	        return new ResolveDraftRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.draftId = source["draftId"];
	        this.checksum = source["checksum"];
	    }
	}
	export class ResolveVaultPathRequest {
	    sessionId: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new ResolveVaultPathRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.path = source["path"];
	    }
	}
	export class Result___atlas_internal_app_EditApplyResult_ {
	    ok: boolean;
	    value?: EditApplyResult[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_app_EditApplyResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], EditApplyResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_assistant_CommandView_ {
	    ok: boolean;
	    value?: assistant.CommandView[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_assistant_CommandView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.CommandView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_assistant_EditOperation_ {
	    ok: boolean;
	    value?: assistant.EditOperation[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_assistant_EditOperation_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.EditOperation);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_assistant_FileEdit_ {
	    ok: boolean;
	    value?: assistant.FileEdit[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_assistant_FileEdit_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.FileEdit);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_gitversion_MergeBackupOperation_ {
	    ok: boolean;
	    value?: gitversion.MergeBackupOperation[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_gitversion_MergeBackupOperation_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.MergeBackupOperation);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_session_Recent_ {
	    ok: boolean;
	    value?: session.Recent[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_session_Recent_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], session.Recent);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_vault_BrokenLink_ {
	    ok: boolean;
	    value?: vault.BrokenLink[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_vault_BrokenLink_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.BrokenLink);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_vault_JournalEntry_ {
	    ok: boolean;
	    value?: vault.JournalEntry[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_vault_JournalEntry_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.JournalEntry);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_vault_NamedWorkspace_ {
	    ok: boolean;
	    value?: vault.NamedWorkspace[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_vault_NamedWorkspace_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.NamedWorkspace);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_vault_RefactorRecoveryView_ {
	    ok: boolean;
	    value?: vault.RefactorRecoveryView[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_vault_RefactorRecoveryView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.RefactorRecoveryView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___atlas_internal_vault_TemplateInfo_ {
	    ok: boolean;
	    value?: vault.TemplateInfo[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___atlas_internal_vault_TemplateInfo_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.TemplateInfo);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result___string_ {
	    ok: boolean;
	    value?: string[];
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result___string_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = source["value"];
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AnswerStarted_ {
	    ok: boolean;
	    value?: AnswerStarted;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AnswerStarted_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AnswerStarted);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AttachmentImportResponse_ {
	    ok: boolean;
	    value?: AttachmentImportResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AttachmentImportResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AttachmentImportResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AttachmentPage_ {
	    ok: boolean;
	    value?: AttachmentPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AttachmentPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AttachmentPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AttachmentScanStatus_ {
	    ok: boolean;
	    value?: AttachmentScanStatus;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AttachmentScanStatus_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AttachmentScanStatus);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AttachmentSettingsPreview_ {
	    ok: boolean;
	    value?: AttachmentSettingsPreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AttachmentSettingsPreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AttachmentSettingsPreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AttachmentSettingsView_ {
	    ok: boolean;
	    value?: AttachmentSettingsView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AttachmentSettingsView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AttachmentSettingsView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_AutoCommitBatchStatus_ {
	    ok: boolean;
	    value?: AutoCommitBatchStatus;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_AutoCommitBatchStatus_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], AutoCommitBatchStatus);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_BasesPageResponse_ {
	    ok: boolean;
	    value?: BasesPageResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_BasesPageResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], BasesPageResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_BasesParseResponse_ {
	    ok: boolean;
	    value?: BasesParseResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_BasesParseResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], BasesParseResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_CaptureCallSnapshot_ {
	    ok: boolean;
	    value?: CaptureCallSnapshot;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_CaptureCallSnapshot_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], CaptureCallSnapshot);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_CitationResponse_ {
	    ok: boolean;
	    value?: CitationResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_CitationResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], CitationResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_CollectionPage_ {
	    ok: boolean;
	    value?: CollectionPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_CollectionPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], CollectionPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_DiagnosticReport_ {
	    ok: boolean;
	    value?: DiagnosticReport;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_DiagnosticReport_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], DiagnosticReport);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_DiagnosticSnapshot_ {
	    ok: boolean;
	    value?: DiagnosticSnapshot;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_DiagnosticSnapshot_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], DiagnosticSnapshot);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_Done_ {
	    ok: boolean;
	    value?: Done;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_Done_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], Done);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_EditorWindowInfo_ {
	    ok: boolean;
	    value?: EditorWindowInfo;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_EditorWindowInfo_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], EditorWindowInfo);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_ExportDestinationChoice_ {
	    ok: boolean;
	    value?: ExportDestinationChoice;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_ExportDestinationChoice_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], ExportDestinationChoice);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_ExportTaskView_ {
	    ok: boolean;
	    value?: ExportTaskView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_ExportTaskView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], ExportTaskView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_ForgetPreview_ {
	    ok: boolean;
	    value?: ForgetPreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_ForgetPreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], ForgetPreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_GenerateConfirmResponse_ {
	    ok: boolean;
	    value?: GenerateConfirmResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_GenerateConfirmResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], GenerateConfirmResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_GitTemplatePreview_ {
	    ok: boolean;
	    value?: GitTemplatePreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_GitTemplatePreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], GitTemplatePreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_GraphResponse_ {
	    ok: boolean;
	    value?: GraphResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_GraphResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], GraphResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_ImportResponse_ {
	    ok: boolean;
	    value?: ImportResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_ImportResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], ImportResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_LinkPreview_ {
	    ok: boolean;
	    value?: LinkPreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_LinkPreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], LinkPreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_LinkedResponse_ {
	    ok: boolean;
	    value?: LinkedResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_LinkedResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], LinkedResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_MentionPageResponse_ {
	    ok: boolean;
	    value?: MentionPageResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_MentionPageResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], MentionPageResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_MentionSnapshotView_ {
	    ok: boolean;
	    value?: MentionSnapshotView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_MentionSnapshotView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], MentionSnapshotView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_NavigationView_ {
	    ok: boolean;
	    value?: NavigationView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_NavigationView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], NavigationView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_NoteInfo_ {
	    ok: boolean;
	    value?: NoteInfo;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_NoteInfo_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], NoteInfo);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_NoteLinkResponse_ {
	    ok: boolean;
	    value?: NoteLinkResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_NoteLinkResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], NoteLinkResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_NotesSettingsView_ {
	    ok: boolean;
	    value?: NotesSettingsView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_NotesSettingsView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], NotesSettingsView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_OpenIndexedResponse_ {
	    ok: boolean;
	    value?: OpenIndexedResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_OpenIndexedResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], OpenIndexedResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_OpenResponse_ {
	    ok: boolean;
	    value?: OpenResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_OpenResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], OpenResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_PDFInfoResponse_ {
	    ok: boolean;
	    value?: PDFInfoResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_PDFInfoResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], PDFInfoResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_PDFResponse_ {
	    ok: boolean;
	    value?: PDFResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_PDFResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], PDFResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_PickFilesResponse_ {
	    ok: boolean;
	    value?: PickFilesResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_PickFilesResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], PickFilesResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_PreviewResponse_ {
	    ok: boolean;
	    value?: PreviewResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_PreviewResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], PreviewResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_PrivacyView_ {
	    ok: boolean;
	    value?: PrivacyView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_PrivacyView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], PrivacyView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_ProblemPage_ {
	    ok: boolean;
	    value?: ProblemPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_ProblemPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], ProblemPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_RefactorPlanView_ {
	    ok: boolean;
	    value?: RefactorPlanView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_RefactorPlanView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], RefactorPlanView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_RendererSettings_ {
	    ok: boolean;
	    value?: RendererSettings;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_RendererSettings_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], RendererSettings);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SaveReceipt {
	    fileId: string;
	    revision: string;
	    editSeq: number;
	    indexState: string;
	    path?: string;
	    created?: boolean;
	    attachment?: vault.Attachment;
	    historyWarning?: vault.HistoryWarning;
	    autoCommit?: AutoCommitStatus;
	
	    static createFrom(source: any = {}) {
	        return new SaveReceipt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.indexState = source["indexState"];
	        this.path = source["path"];
	        this.created = source["created"];
	        this.attachment = this.convertValues(source["attachment"], vault.Attachment);
	        this.historyWarning = this.convertValues(source["historyWarning"], vault.HistoryWarning);
	        this.autoCommit = this.convertValues(source["autoCommit"], AutoCommitStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SaveOperation {
	    status: string;
	    receipt?: SaveReceipt;
	
	    static createFrom(source: any = {}) {
	        return new SaveOperation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.receipt = this.convertValues(source["receipt"], SaveReceipt);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_SaveOperation_ {
	    ok: boolean;
	    value?: SaveOperation;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_SaveOperation_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], SaveOperation);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_SaveReceipt_ {
	    ok: boolean;
	    value?: SaveReceipt;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_SaveReceipt_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], SaveReceipt);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SearchHit {
	    fileId: string;
	    path: string;
	    title: string;
	    heading: string;
	    revision: string;
	    snippet: string;
	    kind: string;
	    line: number;
	    firstLine: number;
	    lastLine: number;
	    totalMatchingSections: number;
	    highlights: search.Highlight[];
	
	    static createFrom(source: any = {}) {
	        return new SearchHit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.heading = source["heading"];
	        this.revision = source["revision"];
	        this.snippet = source["snippet"];
	        this.kind = source["kind"];
	        this.line = source["line"];
	        this.firstLine = source["firstLine"];
	        this.lastLine = source["lastLine"];
	        this.totalMatchingSections = source["totalMatchingSections"];
	        this.highlights = this.convertValues(source["highlights"], search.Highlight);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SearchResponse {
	    items: SearchHit[];
	    requestId: string;
	    nextCursor: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SearchResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], SearchHit);
	        this.requestId = source["requestId"];
	        this.nextCursor = source["nextCursor"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_SearchResponse_ {
	    ok: boolean;
	    value?: SearchResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_SearchResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], SearchResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SpellCheckResponse {
	    key: string;
	    version: number;
	    findings: spell.Finding[];
	
	    static createFrom(source: any = {}) {
	        return new SpellCheckResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.version = source["version"];
	        this.findings = this.convertValues(source["findings"], spell.Finding);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_SpellCheckResponse_ {
	    ok: boolean;
	    value?: SpellCheckResponse;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_SpellCheckResponse_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], SpellCheckResponse);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TemplatePrepareResult {
	    template: vault.TemplateInfo;
	    inspection: vault.TemplateInspection;
	    fields: vault.TemplateField[];
	
	    static createFrom(source: any = {}) {
	        return new TemplatePrepareResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.template = this.convertValues(source["template"], vault.TemplateInfo);
	        this.inspection = this.convertValues(source["inspection"], vault.TemplateInspection);
	        this.fields = this.convertValues(source["fields"], vault.TemplateField);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_app_TemplatePrepareResult_ {
	    ok: boolean;
	    value?: TemplatePrepareResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_app_TemplatePrepareResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], TemplatePrepareResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_Answer_ {
	    ok: boolean;
	    value?: assistant.Answer;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_Answer_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.Answer);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ChatExportPreview_ {
	    ok: boolean;
	    value?: assistant.ChatExportPreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ChatExportPreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ChatExportPreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ChatExportResult_ {
	    ok: boolean;
	    value?: assistant.ChatExportResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ChatExportResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ChatExportResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ChatPage_ {
	    ok: boolean;
	    value?: assistant.ChatPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ChatPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ChatPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ChatSearchPage_ {
	    ok: boolean;
	    value?: assistant.ChatSearchPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ChatSearchPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ChatSearchPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ChatVerifyStatus_ {
	    ok: boolean;
	    value?: assistant.ChatVerifyStatus;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ChatVerifyStatus_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ChatVerifyStatus);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_Chat_ {
	    ok: boolean;
	    value?: assistant.Chat;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_Chat_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.Chat);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_EditUndoPreview_ {
	    ok: boolean;
	    value?: assistant.EditUndoPreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_EditUndoPreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.EditUndoPreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_EditUndoResult_ {
	    ok: boolean;
	    value?: assistant.EditUndoResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_EditUndoResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.EditUndoResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ExchangePage_ {
	    ok: boolean;
	    value?: assistant.ExchangePage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ExchangePage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ExchangePage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_HistoryStatus_ {
	    ok: boolean;
	    value?: assistant.HistoryStatus;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_HistoryStatus_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.HistoryStatus);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_ModelList_ {
	    ok: boolean;
	    value?: assistant.ModelList;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_ModelList_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.ModelList);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_Plan_ {
	    ok: boolean;
	    value?: assistant.Plan;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_Plan_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.Plan);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_assistant_SettingsView_ {
	    ok: boolean;
	    value?: assistant.SettingsView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_assistant_SettingsView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], assistant.SettingsView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_document_MarkdownCheck_ {
	    ok: boolean;
	    value?: document.MarkdownCheck;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_document_MarkdownCheck_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], document.MarkdownCheck);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_document_MarkdownFormatView_ {
	    ok: boolean;
	    value?: document.MarkdownFormatView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_document_MarkdownFormatView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], document.MarkdownFormatView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_document_TOCResult_ {
	    ok: boolean;
	    value?: document.TOCResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_document_TOCResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], document.TOCResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_export_Plan_ {
	    ok: boolean;
	    value?: exporter.Plan;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_export_Plan_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], exporter.Plan);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_CommitResult_ {
	    ok: boolean;
	    value?: gitversion.CommitResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_CommitResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.CommitResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_CommitReview_ {
	    ok: boolean;
	    value?: gitversion.CommitReview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_CommitReview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.CommitReview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_Comparison_ {
	    ok: boolean;
	    value?: gitversion.Comparison;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_Comparison_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.Comparison);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_History_ {
	    ok: boolean;
	    value?: gitversion.History;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_History_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.History);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_MergePlan_ {
	    ok: boolean;
	    value?: gitversion.MergePlan;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_MergePlan_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.MergePlan);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_MergeRecovery_ {
	    ok: boolean;
	    value?: gitversion.MergeRecovery;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_MergeRecovery_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.MergeRecovery);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_MergeResult_ {
	    ok: boolean;
	    value?: gitversion.MergeResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_MergeResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.MergeResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_Range_ {
	    ok: boolean;
	    value?: gitversion.Range;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_Range_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.Range);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_Settings_ {
	    ok: boolean;
	    value?: gitversion.Settings;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_Settings_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.Settings);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_Snapshot_ {
	    ok: boolean;
	    value?: gitversion.Snapshot;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_Snapshot_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.Snapshot);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_SyncDestination_ {
	    ok: boolean;
	    value?: gitversion.SyncDestination;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_SyncDestination_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.SyncDestination);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_SyncDiagnosis_ {
	    ok: boolean;
	    value?: gitversion.SyncDiagnosis;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_SyncDiagnosis_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.SyncDiagnosis);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_SyncResult_ {
	    ok: boolean;
	    value?: gitversion.SyncResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_SyncResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.SyncResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_SyncReview_ {
	    ok: boolean;
	    value?: gitversion.SyncReview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_SyncReview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.SyncReview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_gitversion_Version_ {
	    ok: boolean;
	    value?: gitversion.Version;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_gitversion_Version_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], gitversion.Version);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_index_Status_ {
	    ok: boolean;
	    value?: index.Status;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_index_Status_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], index.Status);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_index_TagPage_ {
	    ok: boolean;
	    value?: index.TagPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_index_TagPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], index.TagPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_session_ForgetResult_ {
	    ok: boolean;
	    value?: session.ForgetResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_session_ForgetResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], session.ForgetResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_Asset_ {
	    ok: boolean;
	    value?: vault.Asset;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_Asset_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.Asset);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_AttachmentPlan_ {
	    ok: boolean;
	    value?: vault.AttachmentPlan;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_AttachmentPlan_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.AttachmentPlan);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_AutoSaveSettings_ {
	    ok: boolean;
	    value?: vault.AutoSaveSettings;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_AutoSaveSettings_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.AutoSaveSettings);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_BookmarkCatalog_ {
	    ok: boolean;
	    value?: vault.BookmarkCatalog;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_BookmarkCatalog_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.BookmarkCatalog);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_CaptureTarget_ {
	    ok: boolean;
	    value?: vault.CaptureTarget;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_CaptureTarget_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.CaptureTarget);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_CopyResult_ {
	    ok: boolean;
	    value?: vault.CopyResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_CopyResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.CopyResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_DeletePreview_ {
	    ok: boolean;
	    value?: vault.DeletePreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_DeletePreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.DeletePreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_DeleteReport_ {
	    ok: boolean;
	    value?: vault.DeleteReport;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_DeleteReport_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.DeleteReport);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_DictionaryCatalog_ {
	    ok: boolean;
	    value?: vault.DictionaryCatalog;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_DictionaryCatalog_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.DictionaryCatalog);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_DirectoryPage_ {
	    ok: boolean;
	    value?: vault.DirectoryPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_DirectoryPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.DirectoryPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_Document_ {
	    ok: boolean;
	    value?: vault.Document;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_Document_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.Document);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_DraftEntry_ {
	    ok: boolean;
	    value?: vault.DraftEntry;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_DraftEntry_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.DraftEntry);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_HistoryVersionView_ {
	    ok: boolean;
	    value?: vault.HistoryVersionView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_HistoryVersionView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.HistoryVersionView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_HistoryView_ {
	    ok: boolean;
	    value?: vault.HistoryView;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_HistoryView_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.HistoryView);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_MovePreview_ {
	    ok: boolean;
	    value?: vault.MovePreview;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_MovePreview_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.MovePreview);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_MoveResult_ {
	    ok: boolean;
	    value?: vault.MoveResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_MoveResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.MoveResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_NamedWorkspace_ {
	    ok: boolean;
	    value?: vault.NamedWorkspace;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_NamedWorkspace_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.NamedWorkspace);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_Node_ {
	    ok: boolean;
	    value?: vault.Node;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_Node_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.Node);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_NoteResult_ {
	    ok: boolean;
	    value?: vault.NoteResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_NoteResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.NoteResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_RecoverySnapshot_ {
	    ok: boolean;
	    value?: vault.RecoverySnapshot;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_RecoverySnapshot_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.RecoverySnapshot);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_RefactorDiffPage_ {
	    ok: boolean;
	    value?: vault.RefactorDiffPage;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_RefactorDiffPage_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.RefactorDiffPage);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_RefactorReport_ {
	    ok: boolean;
	    value?: vault.RefactorReport;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_RefactorReport_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.RefactorReport);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_vault_UndoReport_ {
	    ok: boolean;
	    value?: vault.UndoReport;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_UndoReport_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.UndoReport);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class SaveRequest {
	    sessionId: string;
	    fileId: string;
	    expectedRevision: string;
	    text: string;
	    editSeq: number;
	    operationId: string;
	    normalizeEol: string;
	    auto?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SaveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.expectedRevision = source["expectedRevision"];
	        this.text = source["text"];
	        this.editSeq = source["editSeq"];
	        this.operationId = source["operationId"];
	        this.normalizeEol = source["normalizeEol"];
	        this.auto = source["auto"];
	    }
	}
	export class SaveSearchRequest {
	    sessionId: string;
	    revision: string;
	    id?: string;
	    name: string;
	    query: string;
	    namesOnly: boolean;
	    exactTag?: string;
	    scopeId?: string;
	    scopePath?: string;
	
	    static createFrom(source: any = {}) {
	        return new SaveSearchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.revision = source["revision"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.query = source["query"];
	        this.namesOnly = source["namesOnly"];
	        this.exactTag = source["exactTag"];
	        this.scopeId = source["scopeId"];
	        this.scopePath = source["scopePath"];
	    }
	}
	
	
	export class SearchRequest {
	    sessionId: string;
	    query: string;
	    scopeId: string;
	    requestId: string;
	    cursor: string;
	    limit: number;
	    namesOnly: boolean;
	    exactTag?: string;
	
	    static createFrom(source: any = {}) {
	        return new SearchRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.query = source["query"];
	        this.scopeId = source["scopeId"];
	        this.requestId = source["requestId"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	        this.namesOnly = source["namesOnly"];
	        this.exactTag = source["exactTag"];
	    }
	}
	
	
	export class SessionRef {
	    sessionId: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	    }
	}
	export class SnippetRequest {
	    sessionId: string;
	    jobId: string;
	    engine: string;
	    source: string;
	    scale: number;
	
	    static createFrom(source: any = {}) {
	        return new SnippetRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.engine = source["engine"];
	        this.source = source["source"];
	        this.scale = source["scale"];
	    }
	}
	export class SpellCheckRequest {
	    sessionId: string;
	    key: string;
	    version: number;
	    text: string;
	    language?: string;
	
	    static createFrom(source: any = {}) {
	        return new SpellCheckRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.key = source["key"];
	        this.version = source["version"];
	        this.text = source["text"];
	        this.language = source["language"];
	    }
	}
	
	export class StartMentionsRequest {
	    sessionId: string;
	    fileId: string;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new StartMentionsRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	    }
	}
	export class TOCRequest {
	    sessionId: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new TOCRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.text = source["text"];
	    }
	}
	export class TagCloudRequest {
	    sessionId: string;
	    requestId?: string;
	    cursor: string;
	
	    static createFrom(source: any = {}) {
	        return new TagCloudRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.requestId = source["requestId"];
	        this.cursor = source["cursor"];
	    }
	}
	export class TemplateCopyRequest {
	    sessionId: string;
	    templateId: string;
	    name?: string;
	    operationId: string;
	
	    static createFrom(source: any = {}) {
	        return new TemplateCopyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.templateId = source["templateId"];
	        this.name = source["name"];
	        this.operationId = source["operationId"];
	    }
	}
	export class TemplateCreateRequest {
	    sessionId: string;
	    operationId: string;
	    templateId: string;
	    expectedRevision?: string;
	    parentPath: string;
	    name: string;
	    selection: string;
	    yamlValues: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new TemplateCreateRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.operationId = source["operationId"];
	        this.templateId = source["templateId"];
	        this.expectedRevision = source["expectedRevision"];
	        this.parentPath = source["parentPath"];
	        this.name = source["name"];
	        this.selection = source["selection"];
	        this.yamlValues = source["yamlValues"];
	    }
	}
	export class TemplatePrepareRequest {
	    sessionId: string;
	    templateId: string;
	    expectedRevision?: string;
	    sourceText: string;
	
	    static createFrom(source: any = {}) {
	        return new TemplatePrepareRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.templateId = source["templateId"];
	        this.expectedRevision = source["expectedRevision"];
	        this.sourceText = source["sourceText"];
	    }
	}
	
	export class ToolRequest {
	    sessionId: string;
	    kind: string;
	    clear: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ToolRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.kind = source["kind"];
	        this.clear = source["clear"];
	    }
	}
	export class UndoOperationRequest {
	    sessionId: string;
	    entryId?: string;
	    acceptAlternative?: boolean;
	    confirmChangedCopy?: boolean;
	    planId?: string;
	    acceptRisk?: boolean;
	    buffers?: vault.OpenNoteBuffer[];
	
	    static createFrom(source: any = {}) {
	        return new UndoOperationRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.entryId = source["entryId"];
	        this.acceptAlternative = source["acceptAlternative"];
	        this.confirmChangedCopy = source["confirmChangedCopy"];
	        this.planId = source["planId"];
	        this.acceptRisk = source["acceptRisk"];
	        this.buffers = this.convertValues(source["buffers"], vault.OpenNoteBuffer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ValidateDiagramRequest {
	    sessionId: string;
	    jobId: string;
	    engine: string;
	    source: string;
	    scale: number;
	
	    static createFrom(source: any = {}) {
	        return new ValidateDiagramRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.jobId = source["jobId"];
	        this.engine = source["engine"];
	        this.source = source["source"];
	        this.scale = source["scale"];
	    }
	}
	export class VisualRequest {
	    sessionId: string;
	    fromId: string;
	    target: string;
	    wiki: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VisualRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.fromId = source["fromId"];
	        this.target = source["target"];
	        this.wiki = source["wiki"];
	    }
	}

}

export namespace assistant {
	
	export class DiffFile {
	    id: string;
	    path: string;
	    diff: string;
	
	    static createFrom(source: any = {}) {
	        return new DiffFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.diff = source["diff"];
	    }
	}
	export class ChangeDraft {
	    files: DiffFile[];
	
	    static createFrom(source: any = {}) {
	        return new ChangeDraft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = this.convertValues(source["files"], DiffFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DiagramCode {
	    engine: string;
	    code: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagramCode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.engine = source["engine"];
	        this.code = source["code"];
	    }
	}
	export class GeneratedDocument {
	    type: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new GeneratedDocument(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.text = source["text"];
	    }
	}
	export class Finding {
	    category: string;
	    text: string;
	    sourceIds: string[];
	    confirmed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Finding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.category = source["category"];
	        this.text = source["text"];
	        this.sourceIds = source["sourceIds"];
	        this.confirmed = source["confirmed"];
	    }
	}
	export class FileEdit {
	    path: string;
	    revision: string;
	    before: string;
	    after: string;
	    diff: string;
	
	    static createFrom(source: any = {}) {
	        return new FileEdit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.revision = source["revision"];
	        this.before = source["before"];
	        this.after = source["after"];
	        this.diff = source["diff"];
	    }
	}
	export class Draft {
	    edits?: FileEdit[];
	    findings?: Finding[];
	    document?: GeneratedDocument;
	    diagram?: DiagramCode;
	    change?: ChangeDraft;
	
	    static createFrom(source: any = {}) {
	        return new Draft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.edits = this.convertValues(source["edits"], FileEdit);
	        this.findings = this.convertValues(source["findings"], Finding);
	        this.document = this.convertValues(source["document"], GeneratedDocument);
	        this.diagram = this.convertValues(source["diagram"], DiagramCode);
	        this.change = this.convertValues(source["change"], ChangeDraft);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Answer {
	    requestId: string;
	    chatId?: string;
	    ordinal?: number;
	    seq: number;
	    status: string;
	    mode: string;
	    text: string;
	    citedIds: string[];
	    unknownIds: string[];
	    finishReason: string;
	    code: string;
	    retryAfter: string;
	    draft?: Draft;
	    draftError?: string;
	    saveError?: string;
	
	    static createFrom(source: any = {}) {
	        return new Answer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestId = source["requestId"];
	        this.chatId = source["chatId"];
	        this.ordinal = source["ordinal"];
	        this.seq = source["seq"];
	        this.status = source["status"];
	        this.mode = source["mode"];
	        this.text = source["text"];
	        this.citedIds = source["citedIds"];
	        this.unknownIds = source["unknownIds"];
	        this.finishReason = source["finishReason"];
	        this.code = source["code"];
	        this.retryAfter = source["retryAfter"];
	        this.draft = this.convertValues(source["draft"], Draft);
	        this.draftError = source["draftError"];
	        this.saveError = source["saveError"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Chat {
	    id: string;
	    version: number;
	    title: string;
	    pinned: boolean;
	    createdAt: number;
	    updatedAt: number;
	    lastOrdinal: number;
	
	    static createFrom(source: any = {}) {
	        return new Chat(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.version = source["version"];
	        this.title = source["title"];
	        this.pinned = source["pinned"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.lastOrdinal = source["lastOrdinal"];
	    }
	}
	export class ChatExportPreview {
	    exportId: string;
	    chatId: string;
	    title: string;
	    defaultName: string;
	    markdown: string;
	    bytes: number;
	    included: number;
	    excluded: number;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new ChatExportPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exportId = source["exportId"];
	        this.chatId = source["chatId"];
	        this.title = source["title"];
	        this.defaultName = source["defaultName"];
	        this.markdown = source["markdown"];
	        this.bytes = source["bytes"];
	        this.included = source["included"];
	        this.excluded = source["excluded"];
	        this.warnings = source["warnings"];
	    }
	}
	export class ChatExportResult {
	    saved: boolean;
	    cancelled?: boolean;
	    name?: string;
	    bytes?: number;
	
	    static createFrom(source: any = {}) {
	        return new ChatExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.saved = source["saved"];
	        this.cancelled = source["cancelled"];
	        this.name = source["name"];
	        this.bytes = source["bytes"];
	    }
	}
	export class ChatPage {
	    chats: Chat[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chats = this.convertValues(source["chats"], Chat);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatSearchHit {
	    chatId: string;
	    chatTitle: string;
	    requestId: string;
	    ordinal: number;
	    kind: string;
	    snippet: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatSearchHit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chatId = source["chatId"];
	        this.chatTitle = source["chatTitle"];
	        this.requestId = source["requestId"];
	        this.ordinal = source["ordinal"];
	        this.kind = source["kind"];
	        this.snippet = source["snippet"];
	    }
	}
	export class ChatSearchPage {
	    hits: ChatSearchHit[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatSearchPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hits = this.convertValues(source["hits"], ChatSearchHit);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ContinuationIssue {
	    requestId: string;
	    ordinal: number;
	    state: string;
	    reason: string;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new ContinuationIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestId = source["requestId"];
	        this.ordinal = source["ordinal"];
	        this.state = source["state"];
	        this.reason = source["reason"];
	        this.path = source["path"];
	    }
	}
	export class ChatVerification {
	    chatId: string;
	    digest: string;
	    issues: ContinuationIssue[];
	    checkedSources: number;
	    uniqueSources: number;
	    running: boolean;
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatVerification(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.chatId = source["chatId"];
	        this.digest = source["digest"];
	        this.issues = this.convertValues(source["issues"], ContinuationIssue);
	        this.checkedSources = source["checkedSources"];
	        this.uniqueSources = source["uniqueSources"];
	        this.running = source["running"];
	        this.cancelled = source["cancelled"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChatVerifyStatus {
	    jobId: string;
	    chatId: string;
	    status: string;
	    done: number;
	    total: number;
	    verification?: ChatVerification;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatVerifyStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.jobId = source["jobId"];
	        this.chatId = source["chatId"];
	        this.status = source["status"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.verification = this.convertValues(source["verification"], ChatVerification);
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CommandView {
	    path: string;
	    name: string;
	    scope: string;
	    provider: string;
	    mode: string;
	    available: boolean;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new CommandView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.scope = source["scope"];
	        this.provider = source["provider"];
	        this.mode = source["mode"];
	        this.available = source["available"];
	        this.reason = source["reason"];
	    }
	}
	export class ContextReply {
	    requestId: string;
	    ordinal: number;
	    question: string;
	    answer: string;
	    masked?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ContextReply(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requestId = source["requestId"];
	        this.ordinal = source["ordinal"];
	        this.question = source["question"];
	        this.answer = source["answer"];
	        this.masked = source["masked"];
	    }
	}
	
	export class ContinuityWarning {
	    digest: string;
	    issues: ContinuationIssue[];
	
	    static createFrom(source: any = {}) {
	        return new ContinuityWarning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.digest = source["digest"];
	        this.issues = this.convertValues(source["issues"], ContinuationIssue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class EditOperationFile {
	    path: string;
	    status: string;
	    undoStatus: string;
	    error?: string;
	    undoError?: string;
	    beforeRevision?: string;
	    expectedRevision?: string;
	    actualRevision?: string;
	
	    static createFrom(source: any = {}) {
	        return new EditOperationFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.status = source["status"];
	        this.undoStatus = source["undoStatus"];
	        this.error = source["error"];
	        this.undoError = source["undoError"];
	        this.beforeRevision = source["beforeRevision"];
	        this.expectedRevision = source["expectedRevision"];
	        this.actualRevision = source["actualRevision"];
	    }
	}
	export class EditOperation {
	    id: string;
	    requestId: string;
	    status: string;
	    createdAt: number;
	    updatedAt: number;
	    undoneAt?: number;
	    files: EditOperationFile[];
	
	    static createFrom(source: any = {}) {
	        return new EditOperation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.requestId = source["requestId"];
	        this.status = source["status"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.undoneAt = source["undoneAt"];
	        this.files = this.convertValues(source["files"], EditOperationFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class EditUndoFile {
	    path: string;
	    eligible: boolean;
	    status: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new EditUndoFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.eligible = source["eligible"];
	        this.status = source["status"];
	        this.reason = source["reason"];
	    }
	}
	export class EditUndoPreview {
	    previewId: string;
	    operationId: string;
	    files: EditUndoFile[];
	    operation: EditOperation;
	
	    static createFrom(source: any = {}) {
	        return new EditUndoPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.previewId = source["previewId"];
	        this.operationId = source["operationId"];
	        this.files = this.convertValues(source["files"], EditUndoFile);
	        this.operation = this.convertValues(source["operation"], EditOperation);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EditUndoResult {
	    operationId: string;
	    previewId: string;
	    operation: EditOperation;
	    files: EditUndoFile[];
	    restored: string[];
	
	    static createFrom(source: any = {}) {
	        return new EditUndoResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.previewId = source["previewId"];
	        this.operation = this.convertValues(source["operation"], EditOperation);
	        this.files = this.convertValues(source["files"], EditUndoFile);
	        this.restored = source["restored"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StoredFeedback {
	    answer: boolean;
	    sources: string[];
	
	    static createFrom(source: any = {}) {
	        return new StoredFeedback(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.answer = source["answer"];
	        this.sources = source["sources"];
	    }
	}
	export class RequestPreview {
	    provider: string;
	    system: string;
	    question: string;
	    json: string;
	    bytes: number;
	    masked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RequestPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.system = source["system"];
	        this.question = source["question"];
	        this.json = source["json"];
	        this.bytes = source["bytes"];
	        this.masked = source["masked"];
	    }
	}
	export class Source {
	    id: string;
	    path: string;
	    heading: string;
	    text: string;
	    revision: string;
	    firstLine: number;
	    lastLine: number;
	    column: number;
	    endColumn: number;
	    editSeq: number;
	    draft: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Source(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.heading = source["heading"];
	        this.text = source["text"];
	        this.revision = source["revision"];
	        this.firstLine = source["firstLine"];
	        this.lastLine = source["lastLine"];
	        this.column = source["column"];
	        this.endColumn = source["endColumn"];
	        this.editSeq = source["editSeq"];
	        this.draft = source["draft"];
	    }
	}
	export class Plan {
	    planId: string;
	    digest: string;
	    model: string;
	    mode: string;
	    sources: Source[];
	    total: number;
	    partial: boolean;
	    expiresAt: number;
	    preview?: RequestPreview;
	    chatId?: string;
	    context?: ContextReply[];
	    continuity?: ContinuityWarning;
	
	    static createFrom(source: any = {}) {
	        return new Plan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.planId = source["planId"];
	        this.digest = source["digest"];
	        this.model = source["model"];
	        this.mode = source["mode"];
	        this.sources = this.convertValues(source["sources"], Source);
	        this.total = source["total"];
	        this.partial = source["partial"];
	        this.expiresAt = source["expiresAt"];
	        this.preview = this.convertValues(source["preview"], RequestPreview);
	        this.chatId = source["chatId"];
	        this.context = this.convertValues(source["context"], ContextReply);
	        this.continuity = this.convertValues(source["continuity"], ContinuityWarning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HistoryExchange {
	    question: string;
	    plan: Plan;
	    answer: Answer;
	    chatId: string;
	    ordinal: number;
	    createdAt?: number;
	    updatedAt?: number;
	    contextRequestIds: string[];
	    feedback: StoredFeedback;
	    operations?: EditOperation[];
	
	    static createFrom(source: any = {}) {
	        return new HistoryExchange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.question = source["question"];
	        this.plan = this.convertValues(source["plan"], Plan);
	        this.answer = this.convertValues(source["answer"], Answer);
	        this.chatId = source["chatId"];
	        this.ordinal = source["ordinal"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	        this.contextRequestIds = source["contextRequestIds"];
	        this.feedback = this.convertValues(source["feedback"], StoredFeedback);
	        this.operations = this.convertValues(source["operations"], EditOperation);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExchangePage {
	    exchanges: HistoryExchange[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new ExchangePage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exchanges = this.convertValues(source["exchanges"], HistoryExchange);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	export class HistoryStatus {
	    available: boolean;
	    noticeRequired: boolean;
	    chats: number;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.noticeRequired = source["noticeRequired"];
	        this.chats = source["chats"];
	        this.reason = source["reason"];
	    }
	}
	export class ModelList {
	    models: string[];
	
	    static createFrom(source: any = {}) {
	        return new ModelList(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.models = source["models"];
	    }
	}
	export class ModelProfileView {
	    id: string;
	    baseUrl: string;
	    model: string;
	    contextTokens: number;
	    outputTokens: number;
	    hasSecret: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ModelProfileView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.contextTokens = source["contextTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.hasSecret = source["hasSecret"];
	    }
	}
	
	
	export class Selection {
	    text: string;
	    digest: string;
	    revision: string;
	    start: number;
	    firstLine: number;
	    column: number;
	    editSeq: number;
	    draft: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Selection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.digest = source["digest"];
	        this.revision = source["revision"];
	        this.start = source["start"];
	        this.firstLine = source["firstLine"];
	        this.column = source["column"];
	        this.editSeq = source["editSeq"];
	        this.draft = source["draft"];
	    }
	}
	export class Settings {
	    mode: string;
	    profileId: string;
	    baseUrl: string;
	    model: string;
	    contextTokens: number;
	    outputTokens: number;
	    externalAllowDirs: string[];
	    externalDenyPaths: string[];
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.profileId = source["profileId"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.contextTokens = source["contextTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.externalAllowDirs = source["externalAllowDirs"];
	        this.externalDenyPaths = source["externalDenyPaths"];
	    }
	}
	export class SettingsView {
	    mode: string;
	    profileId: string;
	    baseUrl: string;
	    model: string;
	    contextTokens: number;
	    outputTokens: number;
	    externalAllowDirs: string[];
	    externalDenyPaths: string[];
	    hasSecret: boolean;
	    profiles: ModelProfileView[];
	
	    static createFrom(source: any = {}) {
	        return new SettingsView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.profileId = source["profileId"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.contextTokens = source["contextTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.externalAllowDirs = source["externalAllowDirs"];
	        this.externalDenyPaths = source["externalDenyPaths"];
	        this.hasSecret = source["hasSecret"];
	        this.profiles = this.convertValues(source["profiles"], ModelProfileView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace bases {
	
	export class Value {
	    kind: string;
	    text?: string;
	    items?: Value[];
	    code?: string;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new Value(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.items = this.convertValues(source["items"], Value);
	        this.code = source["code"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class OutputRow {
	    fileId?: string;
	    path: string;
	    title: string;
	    revision: string;
	    values: Value[];
	    group?: Value;
	
	    static createFrom(source: any = {}) {
	        return new OutputRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.values = this.convertValues(source["values"], Value);
	        this.group = this.convertValues(source["group"], Value);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CalendarDay {
	    date: string;
	    rows: OutputRow[];
	
	    static createFrom(source: any = {}) {
	        return new CalendarDay(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.rows = this.convertValues(source["rows"], OutputRow);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CalendarNoDate {
	    row: OutputRow;
	    value: Value;
	    invalid?: boolean;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new CalendarNoDate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.row = this.convertValues(source["row"], OutputRow);
	        this.value = this.convertValues(source["value"], Value);
	        this.invalid = source["invalid"];
	        this.reason = source["reason"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CalendarPage {
	    month: string;
	    days: CalendarDay[];
	    hasMore?: boolean;
	    nextOffset?: number;
	    monthCount: number;
	    noDate: CalendarNoDate[];
	    noDateCount: number;
	    noDateHasMore?: boolean;
	    noDateNextOffset?: number;
	    noDateComplete?: boolean;
	    nextCursor?: string;
	    noDateNextCursor?: string;
	
	    static createFrom(source: any = {}) {
	        return new CalendarPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.month = source["month"];
	        this.days = this.convertValues(source["days"], CalendarDay);
	        this.hasMore = source["hasMore"];
	        this.nextOffset = source["nextOffset"];
	        this.monthCount = source["monthCount"];
	        this.noDate = this.convertValues(source["noDate"], CalendarNoDate);
	        this.noDateCount = source["noDateCount"];
	        this.noDateHasMore = source["noDateHasMore"];
	        this.noDateNextOffset = source["noDateNextOffset"];
	        this.noDateComplete = source["noDateComplete"];
	        this.nextCursor = source["nextCursor"];
	        this.noDateNextCursor = source["noDateNextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Column {
	    field?: string;
	    formula?: string;
	    name?: string;
	    label?: string;
	
	    static createFrom(source: any = {}) {
	        return new Column(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.formula = source["formula"];
	        this.name = source["name"];
	        this.label = source["label"];
	    }
	}
	export class ColumnMeta {
	    key: string;
	    label: string;
	    computed: boolean;
	    editable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ColumnMeta(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.computed = source["computed"];
	        this.editable = source["editable"];
	    }
	}
	export class Literal {
	    kind: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new Literal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	    }
	}
	export class Condition {
	    field: string;
	    op: string;
	    value: Literal;
	
	    static createFrom(source: any = {}) {
	        return new Condition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.op = source["op"];
	        this.value = this.convertValues(source["value"], Literal);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class View {
	    type: string;
	    field?: string;
	
	    static createFrom(source: any = {}) {
	        return new View(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.field = source["field"];
	    }
	}
	export class Total {
	    func: string;
	    key?: string;
	    star?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Total(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.func = source["func"];
	        this.key = source["key"];
	        this.star = source["star"];
	    }
	}
	export class Order {
	    key: string;
	    desc?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Order(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.desc = source["desc"];
	    }
	}
	export class Definition {
	    from: string;
	    where?: Condition[];
	    select: Column[];
	    groupBy?: string;
	    orderBy?: Order[];
	    totals?: Total[];
	    view: View;
	
	    static createFrom(source: any = {}) {
	        return new Definition(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.where = this.convertValues(source["where"], Condition);
	        this.select = this.convertValues(source["select"], Column);
	        this.groupBy = source["groupBy"];
	        this.orderBy = this.convertValues(source["orderBy"], Order);
	        this.totals = this.convertValues(source["totals"], Total);
	        this.view = this.convertValues(source["view"], View);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Diagnostic {
	    path: string;
	    key?: string;
	    code: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new Diagnostic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.key = source["key"];
	        this.code = source["code"];
	        this.message = source["message"];
	    }
	}
	export class TotalResult {
	    func: string;
	    key?: string;
	    star?: boolean;
	    value: Value;
	    partial?: boolean;
	    skipped?: number;
	
	    static createFrom(source: any = {}) {
	        return new TotalResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.func = source["func"];
	        this.key = source["key"];
	        this.star = source["star"];
	        this.value = this.convertValues(source["value"], Value);
	        this.partial = source["partial"];
	        this.skipped = source["skipped"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Group {
	    value: Value;
	    key: string;
	    rows: OutputRow[];
	    count: number;
	    totals?: TotalResult[];
	    hasMore?: boolean;
	    nextOffset?: number;
	
	    static createFrom(source: any = {}) {
	        return new Group(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = this.convertValues(source["value"], Value);
	        this.key = source["key"];
	        this.rows = this.convertValues(source["rows"], OutputRow);
	        this.count = source["count"];
	        this.totals = this.convertValues(source["totals"], TotalResult);
	        this.hasMore = source["hasMore"];
	        this.nextOffset = source["nextOffset"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class KanbanColumn {
	    key: string;
	    value: Value;
	    title: string;
	    rows: OutputRow[];
	    count: number;
	    hasMore?: boolean;
	    nextOffset?: number;
	    nextCursor?: string;
	
	    static createFrom(source: any = {}) {
	        return new KanbanColumn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = this.convertValues(source["value"], Value);
	        this.title = source["title"];
	        this.rows = this.convertValues(source["rows"], OutputRow);
	        this.count = source["count"];
	        this.hasMore = source["hasMore"];
	        this.nextOffset = source["nextOffset"];
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	

}

export namespace document {
	
	export class Heading {
	    title: string;
	    level: number;
	    line: number;
	
	    static createFrom(source: any = {}) {
	        return new Heading(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.level = source["level"];
	        this.line = source["line"];
	    }
	}
	export class MarkdownFinding {
	    rule: string;
	    message: string;
	    line: number;
	    column: number;
	    severity: string;
	
	    static createFrom(source: any = {}) {
	        return new MarkdownFinding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rule = source["rule"];
	        this.message = source["message"];
	        this.line = source["line"];
	        this.column = source["column"];
	        this.severity = source["severity"];
	    }
	}
	export class MarkdownCheck {
	    findings: MarkdownFinding[];
	
	    static createFrom(source: any = {}) {
	        return new MarkdownCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.findings = this.convertValues(source["findings"], MarkdownFinding);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class TextEdit {
	    start: number;
	    end: number;
	    newText: string;
	
	    static createFrom(source: any = {}) {
	        return new TextEdit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.end = source["end"];
	        this.newText = source["newText"];
	    }
	}
	export class MarkdownFormatView {
	    text: string;
	    changed: boolean;
	    edits: TextEdit[];
	    summary?: string;
	
	    static createFrom(source: any = {}) {
	        return new MarkdownFormatView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.changed = source["changed"];
	        this.edits = this.convertValues(source["edits"], TextEdit);
	        this.summary = source["summary"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Properties {
	    title: string;
	    aliases: string[];
	    tags: string[];
	    kind: string;
	    status: string;
	    owner: string;
	    systems: string[];
	    reviewOn: string;
	    invalid: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Properties(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.aliases = source["aliases"];
	        this.tags = source["tags"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	        this.owner = source["owner"];
	        this.systems = source["systems"];
	        this.reviewOn = source["reviewOn"];
	        this.invalid = source["invalid"];
	    }
	}
	export class TOCResult {
	    state: string;
	    block?: string;
	    checksum?: string;
	    start: number;
	    end: number;
	    count: number;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new TOCResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.block = source["block"];
	        this.checksum = source["checksum"];
	        this.start = source["start"];
	        this.end = source["end"];
	        this.count = source["count"];
	        this.message = source["message"];
	    }
	}

}

export namespace editorwindow {
	
	export class Ack {
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    editSeq: number;
	    accepted: boolean;
	    reason?: string;
	    text?: string;
	
	    static createFrom(source: any = {}) {
	        return new Ack(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.editSeq = source["editSeq"];
	        this.accepted = source["accepted"];
	        this.reason = source["reason"];
	        this.text = source["text"];
	    }
	}
	export class EditSpan {
	    from: number;
	    to: number;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new EditSpan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.text = source["text"];
	    }
	}
	export class ChangeBatch {
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    editSeq: number;
	    changes: EditSpan[];
	
	    static createFrom(source: any = {}) {
	        return new ChangeBatch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.editSeq = source["editSeq"];
	        this.changes = this.convertValues(source["changes"], EditSpan);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class EditorInfo {
	    dirty: boolean;
	    windowId: string;
	    sessionId: string;
	    documentId: string;
	    fileId: string;
	    path: string;
	    title: string;
	    revision: string;
	    editSeq: number;
	    readOnly: boolean;
	    text: string;
	    x?: number;
	    y?: number;
	    width?: number;
	    height?: number;
	    maximized?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EditorInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dirty = source["dirty"];
	        this.windowId = source["windowId"];
	        this.sessionId = source["sessionId"];
	        this.documentId = source["documentId"];
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.readOnly = source["readOnly"];
	        this.text = source["text"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.maximized = source["maximized"];
	    }
	}
	export class Failure {
	    code: string;
	    message: string;
	    retryable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Failure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.retryable = source["retryable"];
	    }
	}
	export class Geometry {
	    windowId: string;
	    documentId: string;
	    x: number;
	    y: number;
	    width: number;
	    height: number;
	    maximized?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Geometry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.maximized = source["maximized"];
	    }
	}
	export class HistoryRequest {
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    direction: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.direction = source["direction"];
	    }
	}
	export class InputState {
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    revision?: string;
	    editSeq: number;
	    dirty?: boolean;
	    conflict?: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new InputState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.dirty = source["dirty"];
	        this.conflict = source["conflict"];
	        this.error = source["error"];
	    }
	}
	export class Result_atlas_internal_editorwindow_Ack_ {
	    ok: boolean;
	    value?: Ack;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_editorwindow_Ack_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], Ack);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Done {
	
	
	    static createFrom(source: any = {}) {
	        return new Done(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	
	    }
	}
	export class Result_atlas_internal_editorwindow_Done_ {
	    ok: boolean;
	    // Go type: Done
	    value?: any;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_editorwindow_Done_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], null);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result_atlas_internal_editorwindow_EditorInfo_ {
	    ok: boolean;
	    value?: EditorInfo;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_editorwindow_EditorInfo_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], EditorInfo);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SaveResult {
	    windowId: string;
	    documentId: string;
	    actionId: string;
	    revision: string;
	    editSeq: number;
	    saved: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new SaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.saved = source["saved"];
	        this.error = source["error"];
	    }
	}
	export class Result_atlas_internal_editorwindow_SaveResult_ {
	    ok: boolean;
	    value?: SaveResult;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_editorwindow_SaveResult_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], SaveResult);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Snapshot {
	    windowId: string;
	    documentId: string;
	    actionId?: string;
	    revision: string;
	    editSeq: number;
	    dirty: boolean;
	    text?: string;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.dirty = source["dirty"];
	        this.text = source["text"];
	        this.error = source["error"];
	    }
	}
	export class Result_atlas_internal_editorwindow_Snapshot_ {
	    ok: boolean;
	    value?: Snapshot;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_editorwindow_Snapshot_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], Snapshot);
	        this.error = this.convertValues(source["error"], Failure);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SaveRequest {
	    windowId: string;
	    documentId: string;
	    actionId: string;
	
	    static createFrom(source: any = {}) {
	        return new SaveRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	    }
	}
	
	
	export class SnapshotRequest {
	    windowId: string;
	    documentId: string;
	    actionId?: string;
	    afterSeq: number;
	
	    static createFrom(source: any = {}) {
	        return new SnapshotRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windowId = source["windowId"];
	        this.documentId = source["documentId"];
	        this.actionId = source["actionId"];
	        this.afterSeq = source["afterSeq"];
	    }
	}

}

export namespace exporter {
	
	export class AssetSummary {
	    key: string;
	    kind: string;
	    path?: string;
	    width?: number;
	    height?: number;
	    caption?: string;
	    usedBy?: string[];
	    skipped?: boolean;
	    source?: string;
	    excluded?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AssetSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.caption = source["caption"];
	        this.usedBy = source["usedBy"];
	        this.skipped = source["skipped"];
	        this.source = source["source"];
	        this.excluded = source["excluded"];
	    }
	}
	export class DestinationView {
	    kind: string;
	    path?: string;
	    name?: string;
	    directory?: string;
	
	    static createFrom(source: any = {}) {
	        return new DestinationView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.directory = source["directory"];
	    }
	}
	export class DocumentSummary {
	    path: string;
	    title: string;
	    revision: string;
	    unsaved?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DocumentSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.title = source["title"];
	        this.revision = source["revision"];
	        this.unsaved = source["unsaved"];
	    }
	}
	export class Exclusion {
	    code: string;
	    message: string;
	    path: string;
	    line: number;
	    target?: string;
	
	    static createFrom(source: any = {}) {
	        return new Exclusion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.path = source["path"];
	        this.line = source["line"];
	        this.target = source["target"];
	    }
	}
	export class Issue {
	    id: string;
	    code: string;
	    message: string;
	    path: string;
	    line: number;
	    target?: string;
	    retryable: boolean;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new Issue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.code = source["code"];
	        this.message = source["message"];
	        this.path = source["path"];
	        this.line = source["line"];
	        this.target = source["target"];
	        this.retryable = source["retryable"];
	        this.status = source["status"];
	    }
	}
	export class Warning {
	    code: string;
	    message: string;
	    path?: string;
	    line?: number;
	    target?: string;
	
	    static createFrom(source: any = {}) {
	        return new Warning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.path = source["path"];
	        this.line = source["line"];
	        this.target = source["target"];
	    }
	}
	export class Summary {
	    documents: DocumentSummary[];
	    assets: AssetSummary[];
	    exclusions: Exclusion[];
	    warnings: Warning[];
	    unsaved?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Summary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.documents = this.convertValues(source["documents"], DocumentSummary);
	        this.assets = this.convertValues(source["assets"], AssetSummary);
	        this.exclusions = this.convertValues(source["exclusions"], Exclusion);
	        this.warnings = this.convertValues(source["warnings"], Warning);
	        this.unsaved = source["unsaved"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Plan {
	    id: string;
	    kind: string;
	    format: string;
	    state: string;
	    canConfirm: boolean;
	    // Go type: time
	    createdAt: any;
	    // Go type: time
	    expiresAt: any;
	    destination?: DestinationView;
	    summary: Summary;
	    issues: Issue[];
	    expired?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Plan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.format = source["format"];
	        this.state = source["state"];
	        this.canConfirm = source["canConfirm"];
	        this.createdAt = this.convertValues(source["createdAt"], null);
	        this.expiresAt = this.convertValues(source["expiresAt"], null);
	        this.destination = this.convertValues(source["destination"], DestinationView);
	        this.summary = this.convertValues(source["summary"], Summary);
	        this.issues = this.convertValues(source["issues"], Issue);
	        this.expired = source["expired"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class WriteResult {
	    status: string;
	    kind: string;
	    path?: string;
	    files?: number;
	    bytes?: number;
	    sha256?: string;
	    printState?: string;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new WriteResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	        this.sha256 = source["sha256"];
	        this.printState = source["printState"];
	        this.message = source["message"];
	    }
	}

}

export namespace gitversion {
	
	export class Change {
	    id: string;
	    path: string;
	    oldPath: string;
	    staged: string;
	    unstaged: string;
	    conflict: boolean;
	    allowed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Change(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.oldPath = source["oldPath"];
	        this.staged = source["staged"];
	        this.unstaged = source["unstaged"];
	        this.conflict = source["conflict"];
	        this.allowed = source["allowed"];
	    }
	}
	export class Commit {
	    oid: string;
	    parents: string[];
	    author: string;
	    time: string;
	    subject: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new Commit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.oid = source["oid"];
	        this.parents = source["parents"];
	        this.author = source["author"];
	        this.time = source["time"];
	        this.subject = source["subject"];
	        this.path = source["path"];
	    }
	}
	export class Snapshot {
	    id: string;
	    head: string;
	    branch: string;
	    upstream: string;
	    ahead: number;
	    behind: number;
	    busy: boolean;
	    changes: Change[];
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.head = source["head"];
	        this.branch = source["branch"];
	        this.upstream = source["upstream"];
	        this.ahead = source["ahead"];
	        this.behind = source["behind"];
	        this.busy = source["busy"];
	        this.changes = this.convertValues(source["changes"], Change);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CommitResult {
	    oid: string;
	    status: Snapshot;
	
	    static createFrom(source: any = {}) {
	        return new CommitResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.oid = source["oid"];
	        this.status = this.convertValues(source["status"], Snapshot);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CommitReview {
	    id: string;
	    branch: string;
	    head: string;
	    message: string;
	    paths: string[];
	    diff: string;
	
	    static createFrom(source: any = {}) {
	        return new CommitReview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.branch = source["branch"];
	        this.head = source["head"];
	        this.message = source["message"];
	        this.paths = source["paths"];
	        this.diff = source["diff"];
	    }
	}
	export class Comparison {
	    text: string;
	    before?: vault.Asset;
	    after?: vault.Asset;
	
	    static createFrom(source: any = {}) {
	        return new Comparison(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.before = this.convertValues(source["before"], vault.Asset);
	        this.after = this.convertValues(source["after"], vault.Asset);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileDiff {
	    path: string;
	    diff: string;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new FileDiff(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.diff = source["diff"];
	        this.bytes = source["bytes"];
	    }
	}
	export class History {
	    items: Commit[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new History(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], Commit);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MergeBackupEntry {
	    id: string;
	    path: string;
	    side: string;
	    oid: string;
	    size: number;
	    exists: boolean;
	    revision?: string;
	
	    static createFrom(source: any = {}) {
	        return new MergeBackupEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.side = source["side"];
	        this.oid = source["oid"];
	        this.size = source["size"];
	        this.exists = source["exists"];
	        this.revision = source["revision"];
	    }
	}
	export class MergeBackupOperation {
	    operationId: string;
	    planId: string;
	    branch: string;
	    localOid: string;
	    remoteOid: string;
	    baseOid: string;
	    createdAt: string;
	    entries: MergeBackupEntry[];
	
	    static createFrom(source: any = {}) {
	        return new MergeBackupOperation(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.planId = source["planId"];
	        this.branch = source["branch"];
	        this.localOid = source["localOid"];
	        this.remoteOid = source["remoteOid"];
	        this.baseOid = source["baseOid"];
	        this.createdAt = source["createdAt"];
	        this.entries = this.convertValues(source["entries"], MergeBackupEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MergeBlock {
	    id: string;
	    kind: string;
	    local: string;
	    remote: string;
	    base?: string;
	    startLine: number;
	    choice: string;
	
	    static createFrom(source: any = {}) {
	        return new MergeBlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.local = source["local"];
	        this.remote = source["remote"];
	        this.base = source["base"];
	        this.startLine = source["startLine"];
	        this.choice = source["choice"];
	    }
	}
	export class MergeSide {
	    exists: boolean;
	    oid?: string;
	    size: number;
	    binary?: boolean;
	    text?: string;
	    mode?: string;
	
	    static createFrom(source: any = {}) {
	        return new MergeSide(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exists = source["exists"];
	        this.oid = source["oid"];
	        this.size = source["size"];
	        this.binary = source["binary"];
	        this.text = source["text"];
	        this.mode = source["mode"];
	    }
	}
	export class MergeFile {
	    id: string;
	    path: string;
	    status: string;
	    kind: string;
	    local: MergeSide;
	    remote: MergeSide;
	    blocks: MergeBlock[];
	    result: string;
	    resultExists: boolean;
	    resultKnown: boolean;
	    resultBinary?: boolean;
	    resolved: boolean;
	    unresolved: number;
	
	    static createFrom(source: any = {}) {
	        return new MergeFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.status = source["status"];
	        this.kind = source["kind"];
	        this.local = this.convertValues(source["local"], MergeSide);
	        this.remote = this.convertValues(source["remote"], MergeSide);
	        this.blocks = this.convertValues(source["blocks"], MergeBlock);
	        this.result = source["result"];
	        this.resultExists = source["resultExists"];
	        this.resultKnown = source["resultKnown"];
	        this.resultBinary = source["resultBinary"];
	        this.resolved = source["resolved"];
	        this.unresolved = source["unresolved"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MergePlan {
	    id: string;
	    branch: string;
	    remote: string;
	    target: string;
	    localOid: string;
	    remoteOid: string;
	    baseOid: string;
	    files: MergeFile[];
	    unresolved: number;
	    generation: number;
	    blocked: boolean;
	    blockReason?: string;
	    truncated: boolean;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new MergePlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.branch = source["branch"];
	        this.remote = source["remote"];
	        this.target = source["target"];
	        this.localOid = source["localOid"];
	        this.remoteOid = source["remoteOid"];
	        this.baseOid = source["baseOid"];
	        this.files = this.convertValues(source["files"], MergeFile);
	        this.unresolved = source["unresolved"];
	        this.generation = source["generation"];
	        this.blocked = source["blocked"];
	        this.blockReason = source["blockReason"];
	        this.truncated = source["truncated"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MergeRecovery {
	    state: string;
	    operationId?: string;
	    planId?: string;
	    branch?: string;
	    localOid?: string;
	    remoteOid?: string;
	    resultTree?: string;
	    resultOid?: string;
	    phase?: string;
	    paths: string[];
	    canContinue: boolean;
	    canCancel: boolean;
	    unsafe: boolean;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new MergeRecovery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.operationId = source["operationId"];
	        this.planId = source["planId"];
	        this.branch = source["branch"];
	        this.localOid = source["localOid"];
	        this.remoteOid = source["remoteOid"];
	        this.resultTree = source["resultTree"];
	        this.resultOid = source["resultOid"];
	        this.phase = source["phase"];
	        this.paths = source["paths"];
	        this.canContinue = source["canContinue"];
	        this.canCancel = source["canCancel"];
	        this.unsafe = source["unsafe"];
	        this.message = source["message"];
	    }
	}
	export class MergeResult {
	    status: Snapshot;
	    oid?: string;
	    paths: string[];
	    operationId?: string;
	    unsafe: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MergeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = this.convertValues(source["status"], Snapshot);
	        this.oid = source["oid"];
	        this.paths = source["paths"];
	        this.operationId = source["operationId"];
	        this.unsafe = source["unsafe"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class Range {
	    files: FileDiff[];
	    total: number;
	    truncated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Range(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = this.convertValues(source["files"], FileDiff);
	        this.total = source["total"];
	        this.truncated = source["truncated"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Settings {
	    root: string;
	    available: boolean;
	    exists: boolean;
	    parent: string;
	    trusted: boolean;
	    remoteEnabled: boolean;
	    initBranch: string;
	    readOnly: boolean;
	    autoCommit: boolean;
	    autoCommitAll: boolean;
	    autoCommitTemplate: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.available = source["available"];
	        this.exists = source["exists"];
	        this.parent = source["parent"];
	        this.trusted = source["trusted"];
	        this.remoteEnabled = source["remoteEnabled"];
	        this.initBranch = source["initBranch"];
	        this.readOnly = source["readOnly"];
	        this.autoCommit = source["autoCommit"];
	        this.autoCommitAll = source["autoCommitAll"];
	        this.autoCommitTemplate = source["autoCommitTemplate"];
	    }
	}
	
	export class SyncDestination {
	    action: string;
	    branch: string;
	    remote: string;
	    target: string;
	    transport: string;
	    safeRemote: string;
	    pushTransport?: string;
	    safePushRemote?: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncDestination(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.branch = source["branch"];
	        this.remote = source["remote"];
	        this.target = source["target"];
	        this.transport = source["transport"];
	        this.safeRemote = source["safeRemote"];
	        this.pushTransport = source["pushTransport"];
	        this.safePushRemote = source["safePushRemote"];
	    }
	}
	export class SyncDiagnosis {
	    action: string;
	    transport: string;
	    safeRemote: string;
	    category: string;
	    hint: string;
	    readable: boolean;
	    readCategory: string;
	    pushTransport?: string;
	    safePushRemote?: string;
	    pushChecked: boolean;
	    pushReadable: boolean;
	    pushCategory?: string;
	    pushUncertain: boolean;
	    checkedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncDiagnosis(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.transport = source["transport"];
	        this.safeRemote = source["safeRemote"];
	        this.category = source["category"];
	        this.hint = source["hint"];
	        this.readable = source["readable"];
	        this.readCategory = source["readCategory"];
	        this.pushTransport = source["pushTransport"];
	        this.safePushRemote = source["safePushRemote"];
	        this.pushChecked = source["pushChecked"];
	        this.pushReadable = source["pushReadable"];
	        this.pushCategory = source["pushCategory"];
	        this.pushUncertain = source["pushUncertain"];
	        this.checkedAt = source["checkedAt"];
	    }
	}
	export class SyncResult {
	    status: Snapshot;
	    unsafe: boolean;
	    relation?: string;
	    nextAction?: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = this.convertValues(source["status"], Snapshot);
	        this.unsafe = source["unsafe"];
	        this.relation = source["relation"];
	        this.nextAction = source["nextAction"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SyncReview {
	    id: string;
	    action: string;
	    remote: string;
	    branch: string;
	    target: string;
	    head: string;
	    commits: Commit[];
	    paths: string[];
	
	    static createFrom(source: any = {}) {
	        return new SyncReview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.action = source["action"];
	        this.remote = source["remote"];
	        this.branch = source["branch"];
	        this.target = source["target"];
	        this.head = source["head"];
	        this.commits = this.convertValues(source["commits"], Commit);
	        this.paths = source["paths"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Version {
	    path: string;
	    text: string;
	    asset?: vault.Asset;
	
	    static createFrom(source: any = {}) {
	        return new Version(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.text = source["text"];
	        this.asset = this.convertValues(source["asset"], vault.Asset);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace index {
	
	export class DiagnosticIssue {
	    path?: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new DiagnosticIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class Diagnostics {
	    indexed: number;
	    stale: number;
	    skipped: number;
	    failed: number;
	    pending: number;
	    lastSuccess: string;
	    bytes: number;
	    issues: DiagnosticIssue[];
	    code: string;
	
	    static createFrom(source: any = {}) {
	        return new Diagnostics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.indexed = source["indexed"];
	        this.stale = source["stale"];
	        this.skipped = source["skipped"];
	        this.failed = source["failed"];
	        this.pending = source["pending"];
	        this.lastSuccess = source["lastSuccess"];
	        this.bytes = source["bytes"];
	        this.issues = this.convertValues(source["issues"], DiagnosticIssue);
	        this.code = source["code"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LinkItem {
	    path: string;
	    label: string;
	    target: string;
	    relation: string;
	    line: number;
	    state: string;
	    revision: string;
	    snippet: string;
	    wiki: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LinkItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.label = source["label"];
	        this.target = source["target"];
	        this.relation = source["relation"];
	        this.line = source["line"];
	        this.state = source["state"];
	        this.revision = source["revision"];
	        this.snippet = source["snippet"];
	        this.wiki = source["wiki"];
	    }
	}
	export class Status {
	    jobId: string;
	    state: string;
	    running: boolean;
	    available: boolean;
	    partial: boolean;
	    scanned: number;
	    indexed: number;
	    skipped: number;
	    failed: number;
	    generation: number;
	    seq: number;
	    code: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.jobId = source["jobId"];
	        this.state = source["state"];
	        this.running = source["running"];
	        this.available = source["available"];
	        this.partial = source["partial"];
	        this.scanned = source["scanned"];
	        this.indexed = source["indexed"];
	        this.skipped = source["skipped"];
	        this.failed = source["failed"];
	        this.generation = source["generation"];
	        this.seq = source["seq"];
	        this.code = source["code"];
	    }
	}
	export class TagCount {
	    key: string;
	    documents: number;
	
	    static createFrom(source: any = {}) {
	        return new TagCount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.documents = source["documents"];
	    }
	}
	export class TagPage {
	    items: TagCount[];
	    nextCursor: string;
	    generation: number;
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TagPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], TagCount);
	        this.nextCursor = source["nextCursor"];
	        this.generation = source["generation"];
	        this.partial = source["partial"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace search {
	
	export class Highlight {
	    start: number;
	    end: number;
	
	    static createFrom(source: any = {}) {
	        return new Highlight(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.end = source["end"];
	    }
	}

}

export namespace session {
	
	export class ForgetResult {
	    complete: boolean;
	    remaining: string[];
	
	    static createFrom(source: any = {}) {
	        return new ForgetResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.complete = source["complete"];
	        this.remaining = source["remaining"];
	    }
	}
	export class Recent {
	    vaultId: string;
	    name: string;
	    // Go type: time
	    lastOpened: any;
	    forgetPending?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Recent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vaultId = source["vaultId"];
	        this.name = source["name"];
	        this.lastOpened = this.convertValues(source["lastOpened"], null);
	        this.forgetPending = source["forgetPending"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace spell {
	
	export class Finding {
	    word: string;
	    start: number;
	    end: number;
	    line: number;
	    column: number;
	    suggestions: string[];
	
	    static createFrom(source: any = {}) {
	        return new Finding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.word = source["word"];
	        this.start = source["start"];
	        this.end = source["end"];
	        this.line = source["line"];
	        this.column = source["column"];
	        this.suggestions = source["suggestions"];
	    }
	}

}

export namespace vault {
	
	export class Asset {
	    mime: string;
	    base64: string;
	    width: number;
	    height: number;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new Asset(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mime = source["mime"];
	        this.base64 = source["base64"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.revision = source["revision"];
	    }
	}
	export class AssistantDraft {
	    question: string;
	    mode: string;
	
	    static createFrom(source: any = {}) {
	        return new AssistantDraft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.question = source["question"];
	        this.mode = source["mode"];
	    }
	}
	export class Attachment {
	    path: string;
	    link: string;
	    revision?: string;
	    kind?: string;
	    mime?: string;
	    width?: number;
	    height?: number;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.link = source["link"];
	        this.revision = source["revision"];
	        this.kind = source["kind"];
	        this.mime = source["mime"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}
	export class AttachmentPlan {
	    operationId: string;
	    fromId: string;
	    folder: string;
	    template: string;
	    base: string;
	    name: string;
	    path: string;
	    link: string;
	    kind: string;
	    mime?: string;
	    width?: number;
	    height?: number;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.operationId = source["operationId"];
	        this.fromId = source["fromId"];
	        this.folder = source["folder"];
	        this.template = source["template"];
	        this.base = source["base"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.link = source["link"];
	        this.kind = source["kind"];
	        this.mime = source["mime"];
	        this.width = source["width"];
	        this.height = source["height"];
	    }
	}
	export class AttachmentSettings {
	    folder: string;
	    template: string;
	    folders?: string[];
	
	    static createFrom(source: any = {}) {
	        return new AttachmentSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folder = source["folder"];
	        this.template = source["template"];
	        this.folders = source["folders"];
	    }
	}
	export class AttachmentSkip {
	    path: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentSkip(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class AttachmentUsage {
	    target: string;
	    expectedPath?: string;
	    sourcePath: string;
	    sourceRevision: string;
	    bufferBaseRevision?: string;
	    sourceKind: string;
	    unsaved: boolean;
	    tabId?: string;
	    editSeq?: number;
	    line: number;
	    raw: string;
	    label?: string;
	    wiki: boolean;
	    relation: string;
	    state: string;
	    candidates?: string[];
	
	    static createFrom(source: any = {}) {
	        return new AttachmentUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.expectedPath = source["expectedPath"];
	        this.sourcePath = source["sourcePath"];
	        this.sourceRevision = source["sourceRevision"];
	        this.bufferBaseRevision = source["bufferBaseRevision"];
	        this.sourceKind = source["sourceKind"];
	        this.unsaved = source["unsaved"];
	        this.tabId = source["tabId"];
	        this.editSeq = source["editSeq"];
	        this.line = source["line"];
	        this.raw = source["raw"];
	        this.label = source["label"];
	        this.wiki = source["wiki"];
	        this.relation = source["relation"];
	        this.state = source["state"];
	        this.candidates = source["candidates"];
	    }
	}
	export class AutoSaveSettings {
	    enabled: boolean;
	    delaySeconds: number;
	
	    static createFrom(source: any = {}) {
	        return new AutoSaveSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.delaySeconds = source["delaySeconds"];
	    }
	}
	export class BookmarkView {
	    id: string;
	    path: string;
	    kind: string;
	    line?: number;
	    heading?: string;
	    headingPath?: string[];
	    context?: string;
	    revision?: string;
	    fileId?: string;
	    state: string;
	    currentLine: number;
	    excerpt?: string;
	    candidateLines?: number[];
	
	    static createFrom(source: any = {}) {
	        return new BookmarkView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.line = source["line"];
	        this.heading = source["heading"];
	        this.headingPath = source["headingPath"];
	        this.context = source["context"];
	        this.revision = source["revision"];
	        this.fileId = source["fileId"];
	        this.state = source["state"];
	        this.currentLine = source["currentLine"];
	        this.excerpt = source["excerpt"];
	        this.candidateLines = source["candidateLines"];
	    }
	}
	export class BookmarkCatalog {
	    revision: string;
	    bookmarks: BookmarkView[];
	
	    static createFrom(source: any = {}) {
	        return new BookmarkCatalog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.revision = source["revision"];
	        this.bookmarks = this.convertValues(source["bookmarks"], BookmarkView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class BrokenLink {
	    sourcePath: string;
	    revision: string;
	    line: number;
	    raw: string;
	    anchor?: string;
	    label?: string;
	    relation: string;
	    wiki: boolean;
	    state: string;
	
	    static createFrom(source: any = {}) {
	        return new BrokenLink(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	        this.revision = source["revision"];
	        this.line = source["line"];
	        this.raw = source["raw"];
	        this.anchor = source["anchor"];
	        this.label = source["label"];
	        this.relation = source["relation"];
	        this.wiki = source["wiki"];
	        this.state = source["state"];
	    }
	}
	export class BusyFile {
	    path: string;
	    draftId?: string;
	    blocked?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new BusyFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.draftId = source["draftId"];
	        this.blocked = source["blocked"];
	    }
	}
	export class CaptureTarget {
	    destination: string;
	    path: string;
	    exists: boolean;
	    fileId?: string;
	    revision?: string;
	
	    static createFrom(source: any = {}) {
	        return new CaptureTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.destination = source["destination"];
	        this.path = source["path"];
	        this.exists = source["exists"];
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	    }
	}
	export class Node {
	    id: string;
	    name: string;
	    path: string;
	    kind: string;
	    readOnly: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Node(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.readOnly = source["readOnly"];
	    }
	}
	export class CopyResult {
	    node: Node;
	
	    static createFrom(source: any = {}) {
	        return new CopyResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = this.convertValues(source["node"], Node);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DeletePreview {
	    nodeId: string;
	    path: string;
	    kind: string;
	    total: number;
	    counts: Record<string, number>;
	    busy: BusyFile[];
	    paths?: string[];
	    planId?: string;
	    permanent: boolean;
	    linkCount: number;
	    links: AttachmentUsage[];
	    partial: boolean;
	    skipped?: AttachmentSkip[];
	
	    static createFrom(source: any = {}) {
	        return new DeletePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodeId = source["nodeId"];
	        this.path = source["path"];
	        this.kind = source["kind"];
	        this.total = source["total"];
	        this.counts = source["counts"];
	        this.busy = this.convertValues(source["busy"], BusyFile);
	        this.paths = source["paths"];
	        this.planId = source["planId"];
	        this.permanent = source["permanent"];
	        this.linkCount = source["linkCount"];
	        this.links = this.convertValues(source["links"], AttachmentUsage);
	        this.partial = source["partial"];
	        this.skipped = this.convertValues(source["skipped"], AttachmentSkip);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DeleteReport {
	    removed: string[];
	    remaining: string[];
	
	    static createFrom(source: any = {}) {
	        return new DeleteReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.removed = source["removed"];
	        this.remaining = source["remaining"];
	    }
	}
	export class DictionaryCatalog {
	    revision: string;
	    words: string[];
	
	    static createFrom(source: any = {}) {
	        return new DictionaryCatalog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.revision = source["revision"];
	        this.words = source["words"];
	    }
	}
	export class DirectoryPage {
	    items: Node[];
	    nextCursor: string;
	    skipped: number;
	
	    static createFrom(source: any = {}) {
	        return new DirectoryPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], Node);
	        this.nextCursor = source["nextCursor"];
	        this.skipped = source["skipped"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Document {
	    fileId: string;
	    path: string;
	    revision: string;
	    text: string;
	    bom: boolean;
	    eol: string;
	    finalNewline: boolean;
	    readOnly: boolean;
	    readOnlyReason: string;
	
	    static createFrom(source: any = {}) {
	        return new Document(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.path = source["path"];
	        this.revision = source["revision"];
	        this.text = source["text"];
	        this.bom = source["bom"];
	        this.eol = source["eol"];
	        this.finalNewline = source["finalNewline"];
	        this.readOnly = source["readOnly"];
	        this.readOnlyReason = source["readOnlyReason"];
	    }
	}
	export class Draft {
	    id: string;
	    vaultId: string;
	    path: string;
	    baseRevision: string;
	    text: string;
	    editSeq: number;
	    // Go type: time
	    updatedAt: any;
	    checksum: string;
	    intendedRevision?: string;
	    generation?: string;
	
	    static createFrom(source: any = {}) {
	        return new Draft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.vaultId = source["vaultId"];
	        this.path = source["path"];
	        this.baseRevision = source["baseRevision"];
	        this.text = source["text"];
	        this.editSeq = source["editSeq"];
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
	        this.checksum = source["checksum"];
	        this.intendedRevision = source["intendedRevision"];
	        this.generation = source["generation"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DraftEntry {
	    draft: Draft;
	    disk?: Document;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new DraftEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.draft = this.convertValues(source["draft"], Draft);
	        this.disk = this.convertValues(source["disk"], Document);
	        this.status = source["status"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HistoryEvent {
	    id: string;
	    operationId: string;
	    // Go type: time
	    at: any;
	    source: string;
	    revision: string;
	    blob: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new HistoryEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.operationId = source["operationId"];
	        this.at = this.convertValues(source["at"], null);
	        this.source = source["source"];
	        this.revision = source["revision"];
	        this.blob = source["blob"];
	        this.size = source["size"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HistoryLimits {
	    maxEvents: number;
	    maxBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new HistoryLimits(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.maxEvents = source["maxEvents"];
	        this.maxBytes = source["maxBytes"];
	    }
	}
	export class HistoryVersionView {
	    event: HistoryEvent;
	    text: string;
	    currentRevision: string;
	    diff: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryVersionView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.event = this.convertValues(source["event"], HistoryEvent);
	        this.text = source["text"];
	        this.currentRevision = source["currentRevision"];
	        this.diff = source["diff"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HistoryView {
	    documentId?: string;
	    path: string;
	    events: HistoryEvent[];
	    incomplete: boolean;
	    warning?: string;
	    limits: HistoryLimits;
	    usageBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new HistoryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.documentId = source["documentId"];
	        this.path = source["path"];
	        this.events = this.convertValues(source["events"], HistoryEvent);
	        this.incomplete = source["incomplete"];
	        this.warning = source["warning"];
	        this.limits = this.convertValues(source["limits"], HistoryLimits);
	        this.usageBytes = source["usageBytes"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HistoryWarning {
	    code: string;
	    message: string;
	    retryable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HistoryWarning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.message = source["message"];
	        this.retryable = source["retryable"];
	    }
	}
	export class JournalEntry {
	    id: string;
	    kind: string;
	    object: string;
	    oldPath: string;
	    newPath: string;
	    // Go type: time
	    at: any;
	    operation?: string;
	    operationId?: string;
	    fileCount?: number;
	    files?: string[];
	    createdPath?: string;
	    createdRevision?: string;
	    reverted?: string[];
	    beforeRevisions?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new JournalEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.object = source["object"];
	        this.oldPath = source["oldPath"];
	        this.newPath = source["newPath"];
	        this.at = this.convertValues(source["at"], null);
	        this.operation = source["operation"];
	        this.operationId = source["operationId"];
	        this.fileCount = source["fileCount"];
	        this.files = source["files"];
	        this.createdPath = source["createdPath"];
	        this.createdRevision = source["createdRevision"];
	        this.reverted = source["reverted"];
	        this.beforeRevisions = source["beforeRevisions"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LayoutWindow {
	    id: string;
	    fileId: string;
	    x: number;
	    y: number;
	    width: number;
	    height: number;
	    maximized?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LayoutWindow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.fileId = source["fileId"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.maximized = source["maximized"];
	    }
	}
	export class LayoutGroup {
	    id: string;
	    areaId: string;
	    name: string;
	    collapsed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LayoutGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.areaId = source["areaId"];
	        this.name = source["name"];
	        this.collapsed = source["collapsed"];
	    }
	}
	export class LayoutView {
	    id: string;
	    fileId: string;
	    areaId?: string;
	    mode: string;
	    previewScroll: number;
	    editorScroll: number;
	    cursor: number;
	    selectionAnchor: number;
	    groupId?: string;
	
	    static createFrom(source: any = {}) {
	        return new LayoutView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.fileId = source["fileId"];
	        this.areaId = source["areaId"];
	        this.mode = source["mode"];
	        this.previewScroll = source["previewScroll"];
	        this.editorScroll = source["editorScroll"];
	        this.cursor = source["cursor"];
	        this.selectionAnchor = source["selectionAnchor"];
	        this.groupId = source["groupId"];
	    }
	}
	export class LayoutArea {
	    id: string;
	    viewKeys: string[];
	    activeKey: string;
	    size: number;
	
	    static createFrom(source: any = {}) {
	        return new LayoutArea(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.viewKeys = source["viewKeys"];
	        this.activeKey = source["activeKey"];
	        this.size = source["size"];
	    }
	}
	export class ViewTab {
	    fileId: string;
	    mode: string;
	    previewScroll: number;
	    editorScroll: number;
	    cursor: number;
	    selectionAnchor: number;
	
	    static createFrom(source: any = {}) {
	        return new ViewTab(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.mode = source["mode"];
	        this.previewScroll = source["previewScroll"];
	        this.editorScroll = source["editorScroll"];
	        this.cursor = source["cursor"];
	        this.selectionAnchor = source["selectionAnchor"];
	    }
	}
	export class Layout {
	    tabs: ViewTab[];
	    activeId: string;
	    sidebarWidth: number;
	    assistantWidth: number;
	    missing: string[];
	    assistantDraft: AssistantDraft;
	    areas?: LayoutArea[];
	    views?: LayoutView[];
	    groups?: LayoutGroup[];
	    windows?: LayoutWindow[];
	    focusedAreaId?: string;
	    activeViewId?: string;
	    limitedRestore?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Layout(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tabs = this.convertValues(source["tabs"], ViewTab);
	        this.activeId = source["activeId"];
	        this.sidebarWidth = source["sidebarWidth"];
	        this.assistantWidth = source["assistantWidth"];
	        this.missing = source["missing"];
	        this.assistantDraft = this.convertValues(source["assistantDraft"], AssistantDraft);
	        this.areas = this.convertValues(source["areas"], LayoutArea);
	        this.views = this.convertValues(source["views"], LayoutView);
	        this.groups = this.convertValues(source["groups"], LayoutGroup);
	        this.windows = this.convertValues(source["windows"], LayoutWindow);
	        this.focusedAreaId = source["focusedAreaId"];
	        this.activeViewId = source["activeViewId"];
	        this.limitedRestore = source["limitedRestore"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	export class SkippedSource {
	    path: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new SkippedSource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class LinkReport {
	    updated: string[];
	    skipped: SkippedSource[];
	
	    static createFrom(source: any = {}) {
	        return new LinkReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.updated = source["updated"];
	        this.skipped = this.convertValues(source["skipped"], SkippedSource);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MergeSource {
	    nodeId?: string;
	    path?: string;
	    revision?: string;
	
	    static createFrom(source: any = {}) {
	        return new MergeSource(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodeId = source["nodeId"];
	        this.path = source["path"];
	        this.revision = source["revision"];
	    }
	}
	export class MovePreview {
	    nodeId: string;
	    targetDirId: string;
	    linkCount: number;
	
	    static createFrom(source: any = {}) {
	        return new MovePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.nodeId = source["nodeId"];
	        this.targetDirId = source["targetDirId"];
	        this.linkCount = source["linkCount"];
	    }
	}
	export class MoveResult {
	    node: Node;
	    links: LinkReport;
	
	    static createFrom(source: any = {}) {
	        return new MoveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = this.convertValues(source["node"], Node);
	        this.links = this.convertValues(source["links"], LinkReport);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NamedWorkspace {
	    name: string;
	    revision: string;
	    layout: Layout;
	
	    static createFrom(source: any = {}) {
	        return new NamedWorkspace(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.revision = source["revision"];
	        this.layout = this.convertValues(source["layout"], Layout);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class NoteResult {
	    node: Node;
	    revision: string;
	    created: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NoteResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.node = this.convertValues(source["node"], Node);
	        this.revision = source["revision"];
	        this.created = source["created"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NotesSettings {
	    dailyMask: string;
	    dailyTemplate?: string;
	    captureDestination: string;
	    hotkey?: string;
	
	    static createFrom(source: any = {}) {
	        return new NotesSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dailyMask = source["dailyMask"];
	        this.dailyTemplate = source["dailyTemplate"];
	        this.captureDestination = source["captureDestination"];
	        this.hotkey = source["hotkey"];
	    }
	}
	export class OpenNoteBuffer {
	    tabId?: string;
	    fileId: string;
	    baseRevision?: string;
	    editSeq?: number;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new OpenNoteBuffer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tabId = source["tabId"];
	        this.fileId = source["fileId"];
	        this.baseRevision = source["baseRevision"];
	        this.editSeq = source["editSeq"];
	        this.text = source["text"];
	    }
	}
	export class PrivacyEntry {
	    path: string;
	    identity?: string;
	    available: boolean;
	    problem?: string;
	
	    static createFrom(source: any = {}) {
	        return new PrivacyEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.identity = source["identity"];
	        this.available = source["available"];
	        this.problem = source["problem"];
	    }
	}
	export class RecoveryVersion {
	    kind: string;
	    text: string;
	    revision: string;
	
	    static createFrom(source: any = {}) {
	        return new RecoveryVersion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.revision = source["revision"];
	    }
	}
	export class RecoveryEntry {
	    id: string;
	    path: string;
	    versions: RecoveryVersion[];
	
	    static createFrom(source: any = {}) {
	        return new RecoveryEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.versions = this.convertValues(source["versions"], RecoveryVersion);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RecoverySnapshot {
	    drafts: DraftEntry[];
	    uncertain: RecoveryEntry[];
	    unreadable: number;
	
	    static createFrom(source: any = {}) {
	        return new RecoverySnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.drafts = this.convertValues(source["drafts"], DraftEntry);
	        this.uncertain = this.convertValues(source["uncertain"], RecoveryEntry);
	        this.unreadable = source["unreadable"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class RefactorDiffPage {
	    path: string;
	    diff: string;
	    offset: number;
	    limit: number;
	    totalLines: number;
	    nextOffset: number;
	    more: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RefactorDiffPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.diff = source["diff"];
	        this.offset = source["offset"];
	        this.limit = source["limit"];
	        this.totalLines = source["totalLines"];
	        this.nextOffset = source["nextOffset"];
	        this.more = source["more"];
	    }
	}
	export class RefactorIssue {
	    sourcePath: string;
	    line: number;
	    raw: string;
	    message: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new RefactorIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	        this.line = source["line"];
	        this.raw = source["raw"];
	        this.message = source["message"];
	        this.reason = source["reason"];
	    }
	}
	export class RefactorRecoveryView {
	    planId: string;
	    operation: string;
	    targetPath?: string;
	    targetPublished: boolean;
	    fileCount: number;
	    // Go type: time
	    at: any;
	
	    static createFrom(source: any = {}) {
	        return new RefactorRecoveryView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.planId = source["planId"];
	        this.operation = source["operation"];
	        this.targetPath = source["targetPath"];
	        this.targetPublished = source["targetPublished"];
	        this.fileCount = source["fileCount"];
	        this.at = this.convertValues(source["at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RefactorReport {
	    planId?: string;
	    operation: string;
	    state: string;
	    applied: string[];
	    created?: string;
	    skipped: SkippedSource[];
	    failed?: SkippedSource;
	    rolledBack: string[];
	
	    static createFrom(source: any = {}) {
	        return new RefactorReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.planId = source["planId"];
	        this.operation = source["operation"];
	        this.state = source["state"];
	        this.applied = source["applied"];
	        this.created = source["created"];
	        this.skipped = this.convertValues(source["skipped"], SkippedSource);
	        this.failed = this.convertValues(source["failed"], SkippedSource);
	        this.rolledBack = source["rolledBack"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class TemplateField {
	    key: string;
	    value: string;
	    available: boolean;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new TemplateField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.value = source["value"];
	        this.available = source["available"];
	        this.reason = source["reason"];
	    }
	}
	export class TemplateInfo {
	    id: string;
	    name: string;
	    title: string;
	    source: string;
	    path?: string;
	    revision?: string;
	
	    static createFrom(source: any = {}) {
	        return new TemplateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.title = source["title"];
	        this.source = source["source"];
	        this.path = source["path"];
	        this.revision = source["revision"];
	    }
	}
	export class TemplateInspection {
	    variables: string[];
	    yamlKeys: string[];
	    usesSelection: boolean;
	    usesDate: boolean;
	    usesName: boolean;
	    usesFolder: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TemplateInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.variables = source["variables"];
	        this.yamlKeys = source["yamlKeys"];
	        this.usesSelection = source["usesSelection"];
	        this.usesDate = source["usesDate"];
	        this.usesName = source["usesName"];
	        this.usesFolder = source["usesFolder"];
	    }
	}
	export class UndoConflict {
	    kind: string;
	    path?: string;
	    proposedName?: string;
	    proposedPath?: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new UndoConflict(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.path = source["path"];
	        this.proposedName = source["proposedName"];
	        this.proposedPath = source["proposedPath"];
	        this.message = source["message"];
	    }
	}
	export class UndoReport {
	    entryId: string;
	    kind: string;
	    previousPath?: string;
	    path?: string;
	    node?: Node;
	    links: LinkReport;
	    conflict?: UndoConflict;
	    conflicts?: UndoConflict[];
	    files?: string[];
	    removed?: string[];
	    deletePreview?: DeletePreview;
	
	    static createFrom(source: any = {}) {
	        return new UndoReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.entryId = source["entryId"];
	        this.kind = source["kind"];
	        this.previousPath = source["previousPath"];
	        this.path = source["path"];
	        this.node = this.convertValues(source["node"], Node);
	        this.links = this.convertValues(source["links"], LinkReport);
	        this.conflict = this.convertValues(source["conflict"], UndoConflict);
	        this.conflicts = this.convertValues(source["conflicts"], UndoConflict);
	        this.files = source["files"];
	        this.removed = source["removed"];
	        this.deletePreview = this.convertValues(source["deletePreview"], DeletePreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

