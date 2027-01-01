export namespace main {
	
	export class SaveFileSummary {
	    id: string;
	    kind: string;
	    file: string;
	    folder: string;
	    day: string;
	    time: string;
	    modified: string;
	    tasks: number;
	    subjects: number;
	
	    static createFrom(source: any = {}) {
	        return new SaveFileSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.file = source["file"];
	        this.folder = source["folder"];
	        this.day = source["day"];
	        this.time = source["time"];
	        this.modified = source["modified"];
	        this.tasks = source["tasks"];
	        this.subjects = source["subjects"];
	    }
	}

}

