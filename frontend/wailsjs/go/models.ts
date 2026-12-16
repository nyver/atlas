export namespace app {
	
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
	export class Result_atlas_internal_vault_OperationStatus_ {
	    ok: boolean;
	    value?: vault.OperationStatus;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_OperationStatus_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.OperationStatus);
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
	export class Result_atlas_internal_vault_Receipt_ {
	    ok: boolean;
	    value?: vault.Receipt;
	    error?: Failure;
	
	    static createFrom(source: any = {}) {
	        return new Result_atlas_internal_vault_Receipt_(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.value = this.convertValues(source["value"], vault.Receipt);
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
	export class SaveRequest {
	    sessionId: string;
	    fileId: string;
	    expectedRevision: string;
	    text: string;
	    editSeq: number;
	    operationId: string;
	    normalizeEol: string;
	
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

}

export namespace session {
	
	export class Recent {
	    vaultId: string;
	    name: string;
	    // Go type: time
	    lastOpened: any;
	
	    static createFrom(source: any = {}) {
	        return new Recent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vaultId = source["vaultId"];
	        this.name = source["name"];
	        this.lastOpened = this.convertValues(source["lastOpened"], null);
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
	export class Attachment {
	    path: string;
	    link: string;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.link = source["link"];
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
	export class ViewTab {
	    fileId: string;
	    mode: string;
	    previewScroll: number;
	    editorScroll: number;
	
	    static createFrom(source: any = {}) {
	        return new ViewTab(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.mode = source["mode"];
	        this.previewScroll = source["previewScroll"];
	        this.editorScroll = source["editorScroll"];
	    }
	}
	export class Layout {
	    tabs: ViewTab[];
	    activeId: string;
	    sidebarWidth: number;
	    missing: string[];
	
	    static createFrom(source: any = {}) {
	        return new Layout(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tabs = this.convertValues(source["tabs"], ViewTab);
	        this.activeId = source["activeId"];
	        this.sidebarWidth = source["sidebarWidth"];
	        this.missing = source["missing"];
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
	
	export class Receipt {
	    fileId: string;
	    revision: string;
	    editSeq: number;
	    indexState: string;
	
	    static createFrom(source: any = {}) {
	        return new Receipt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fileId = source["fileId"];
	        this.revision = source["revision"];
	        this.editSeq = source["editSeq"];
	        this.indexState = source["indexState"];
	    }
	}
	export class OperationStatus {
	    status: string;
	    receipt?: Receipt;
	
	    static createFrom(source: any = {}) {
	        return new OperationStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.receipt = this.convertValues(source["receipt"], Receipt);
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
	

}

