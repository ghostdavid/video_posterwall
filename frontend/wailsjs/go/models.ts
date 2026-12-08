export namespace core {
	
	export class Action {
	    phase: number;
	    kind: string;
	    dst: string;
	    src?: string;
	    desc: string;
	    group: string;
	    enabled: boolean;
	    skip_reason: string;
	
	    static createFrom(source: any = {}) {
	        return new Action(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.kind = source["kind"];
	        this.dst = source["dst"];
	        this.src = source["src"];
	        this.desc = source["desc"];
	        this.group = source["group"];
	        this.enabled = source["enabled"];
	        this.skip_reason = source["skip_reason"];
	    }
	}
	export class FileInfo {
	    path: string;
	    size: number;
	    mtime: number;
	    ext: string;
	    width: number;
	    height: number;
	    duration: number;
	    codec: string;
	    format: string;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new FileInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size = source["size"];
	        this.mtime = source["mtime"];
	        this.ext = source["ext"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.duration = source["duration"];
	        this.codec = source["codec"];
	        this.format = source["format"];
	        this.note = source["note"];
	    }
	}
	export class Episode {
	    order: number;
	    key: string;
	    video?: FileInfo;
	    title: string;
	    season: number;
	    episode_no: number;
	    cover?: FileInfo;
	    alt_covers: FileInfo[];
	    season_dir: string;
	    nfo_path: string;
	    existing_nfo_path: string;
	    has_nfo: boolean;
	    original_video_name: string;
	    applied_prefix: string;
	    persistent_id: string;
	    source_key: string;
	    recovery_required: boolean;
	    review_required: boolean;
	    nfo_fields: Record<string, string>;
	    fingerprint: string;
	    issues: string[];
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new Episode(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.order = source["order"];
	        this.key = source["key"];
	        this.video = this.convertValues(source["video"], FileInfo);
	        this.title = source["title"];
	        this.season = source["season"];
	        this.episode_no = source["episode_no"];
	        this.cover = this.convertValues(source["cover"], FileInfo);
	        this.alt_covers = this.convertValues(source["alt_covers"], FileInfo);
	        this.season_dir = source["season_dir"];
	        this.nfo_path = source["nfo_path"];
	        this.existing_nfo_path = source["existing_nfo_path"];
	        this.has_nfo = source["has_nfo"];
	        this.original_video_name = source["original_video_name"];
	        this.applied_prefix = source["applied_prefix"];
	        this.persistent_id = source["persistent_id"];
	        this.source_key = source["source_key"];
	        this.recovery_required = source["recovery_required"];
	        this.review_required = source["review_required"];
	        this.nfo_fields = source["nfo_fields"];
	        this.fingerprint = source["fingerprint"];
	        this.issues = source["issues"];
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
	export class Album {
	    root: string;
	    show_name: string;
	    series_id: string;
	    planned_root: string;
	    name_source: string;
	    season_count: number;
	    episodes: Episode[];
	    orphan_images: FileInfo[];
	    ignored_files: number;
	    plan: Action[];
	    warnings: string[];
	    scan_errors: string[];
	    backend_label: string;
	
	    static createFrom(source: any = {}) {
	        return new Album(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.show_name = source["show_name"];
	        this.series_id = source["series_id"];
	        this.planned_root = source["planned_root"];
	        this.name_source = source["name_source"];
	        this.season_count = source["season_count"];
	        this.episodes = this.convertValues(source["episodes"], Episode);
	        this.orphan_images = this.convertValues(source["orphan_images"], FileInfo);
	        this.ignored_files = source["ignored_files"];
	        this.plan = this.convertValues(source["plan"], Action);
	        this.warnings = source["warnings"];
	        this.scan_errors = source["scan_errors"];
	        this.backend_label = source["backend_label"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class JobSummary {
	    ok: number;
	    skipped: number;
	    failed: number;
	    messages: string[];
	    cancelled: boolean;
	    root: string;
	
	    static createFrom(source: any = {}) {
	        return new JobSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.skipped = source["skipped"];
	        this.failed = source["failed"];
	        this.messages = source["messages"];
	        this.cancelled = source["cancelled"];
	        this.root = source["root"];
	    }
	}
	export class Settings {
	    backend: string;
	    season_count: number;
	    show_name: string;
	    show_name_set: boolean;
	    poster_source: string;
	    poster_remove: boolean;
	    season_posters: Record<number, string>;
	    season_poster_remove: number[];
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backend = source["backend"];
	        this.season_count = source["season_count"];
	        this.show_name = source["show_name"];
	        this.show_name_set = source["show_name_set"];
	        this.poster_source = source["poster_source"];
	        this.poster_remove = source["poster_remove"];
	        this.season_posters = source["season_posters"];
	        this.season_poster_remove = source["season_poster_remove"];
	    }
	}

}

export namespace main {
	
	export class JobState {
	    busy: boolean;
	    kind: string;
	    message: string;
	    done: number;
	    total: number;
	    error: string;
	    summary?: core.JobSummary;
	    completion: number;
	
	    static createFrom(source: any = {}) {
	        return new JobState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.busy = source["busy"];
	        this.kind = source["kind"];
	        this.message = source["message"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.error = source["error"];
	        this.summary = this.convertValues(source["summary"], core.JobSummary);
	        this.completion = source["completion"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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
	    album?: core.Album;
	    settings: core.Settings;
	    job: JobState;
	    logs: string[];
	    can_undo: boolean;
	    author: string;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.album = this.convertValues(source["album"], core.Album);
	        this.settings = this.convertValues(source["settings"], core.Settings);
	        this.job = this.convertValues(source["job"], JobState);
	        this.logs = source["logs"];
	        this.can_undo = source["can_undo"];
	        this.author = source["author"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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

