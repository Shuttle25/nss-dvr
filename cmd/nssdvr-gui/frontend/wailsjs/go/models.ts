export namespace dvr {
	
	export class Channel {
	    ID: number;
	    Mask: string;
	    Name: string;
	
	    static createFrom(source: any = {}) {
	        return new Channel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ID = source["ID"];
	        this.Mask = source["Mask"];
	        this.Name = source["Name"];
	    }
	}
	export class DeviceInfo {
	    Serial: string;
	    VendorID: number;
	    Channels: number;
	    Firmware: string;
	
	    static createFrom(source: any = {}) {
	        return new DeviceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Serial = source["Serial"];
	        this.VendorID = source["VendorID"];
	        this.Channels = source["Channels"];
	        this.Firmware = source["Firmware"];
	    }
	}
	export class RecordFile {
	    Channel: number;
	    // Go type: time
	    Start: any;
	    // Go type: time
	    End: any;
	    Size: number;
	    FileIndex: number;
	
	    static createFrom(source: any = {}) {
	        return new RecordFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Channel = source["Channel"];
	        this.Start = this.convertValues(source["Start"], null);
	        this.End = this.convertValues(source["End"], null);
	        this.Size = source["Size"];
	        this.FileIndex = source["FileIndex"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Status {
	    DeviceInfo: DeviceInfo;
	    Channels: Channel[];
	    Recording: boolean;
	    Uptime: number;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.DeviceInfo = this.convertValues(source["DeviceInfo"], DeviceInfo);
	        this.Channels = this.convertValues(source["Channels"], Channel);
	        this.Recording = source["Recording"];
	        this.Uptime = source["Uptime"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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

