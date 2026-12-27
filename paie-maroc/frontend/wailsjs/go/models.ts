export namespace attendance {
	
	export class Device {
	    id: number;
	    name: string;
	    model: string;
	    protocol: string;
	    transport: string;
	    serialNumber: string;
	    host: string;
	    port: number;
	    enabled: boolean;
	    lastStatus: string;
	    lastCheckedAt: string;
	    linkedUsers: number;
	
	    static createFrom(source: any = {}) {
	        return new Device(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.model = source["model"];
	        this.protocol = source["protocol"];
	        this.transport = source["transport"];
	        this.serialNumber = source["serialNumber"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.enabled = source["enabled"];
	        this.lastStatus = source["lastStatus"];
	        this.lastCheckedAt = source["lastCheckedAt"];
	        this.linkedUsers = source["linkedUsers"];
	    }
	}
	export class DiscoveredDevice {
	    host: string;
	    port: number;
	    serialNumber: string;
	    model: string;
	    locked: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DiscoveredDevice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.serialNumber = source["serialNumber"];
	        this.model = source["model"];
	        this.locked = source["locked"];
	    }
	}
	export class Holiday {
	    date: string;
	    name: string;
	    kind: string;
	    paid: boolean;
	    premiumBasisPoints: number;
	    status: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new Holiday(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.paid = source["paid"];
	        this.premiumBasisPoints = source["premiumBasisPoints"];
	        this.status = source["status"];
	        this.source = source["source"];
	    }
	}
	export class PeriodSummaryRow {
	    employeeId: string;
	    employeeName: string;
	    daysWorked: number;
	    workedMinutes: number;
	    lateMinutes: number;
	    overtimeMinutes: number;
	    holidayMinutes: number;
	    anomalyCount: number;
	    suggestedDaysCount: number;
	
	    static createFrom(source: any = {}) {
	        return new PeriodSummaryRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.employeeName = source["employeeName"];
	        this.daysWorked = source["daysWorked"];
	        this.workedMinutes = source["workedMinutes"];
	        this.lateMinutes = source["lateMinutes"];
	        this.overtimeMinutes = source["overtimeMinutes"];
	        this.holidayMinutes = source["holidayMinutes"];
	        this.anomalyCount = source["anomalyCount"];
	        this.suggestedDaysCount = source["suggestedDaysCount"];
	    }
	}
	export class ProbeResult {
	    reachable: boolean;
	    latencyMs: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ProbeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.reachable = source["reachable"];
	        this.latencyMs = source["latencyMs"];
	        this.message = source["message"];
	    }
	}
	export class Profile {
	    model: string;
	    protocols: string[];
	    authentication: string[];
	    faceCapacity: number;
	    fingerCapacity: number;
	    maxEvents: number;
	    notes: string;
	
	    static createFrom(source: any = {}) {
	        return new Profile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.model = source["model"];
	        this.protocols = source["protocols"];
	        this.authentication = source["authentication"];
	        this.faceCapacity = source["faceCapacity"];
	        this.fingerCapacity = source["fingerCapacity"];
	        this.maxEvents = source["maxEvents"];
	        this.notes = source["notes"];
	    }
	}
	export class Punch {
	    id: number;
	    employeeId: string;
	    employeeName: string;
	    deviceId: number;
	    deviceName: string;
	    deviceUserId: string;
	    occurredAt: string;
	    direction: string;
	    verification: string;
	    source: string;
	    note: string;
	    edited: boolean;
	    updatedAt: string;
	    unlinked: boolean;
	    deleted?: boolean;
	    deletedAt?: string;
	    deletedBy?: string;
	    deleteReason?: string;
	
	    static createFrom(source: any = {}) {
	        return new Punch(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.employeeId = source["employeeId"];
	        this.employeeName = source["employeeName"];
	        this.deviceId = source["deviceId"];
	        this.deviceName = source["deviceName"];
	        this.deviceUserId = source["deviceUserId"];
	        this.occurredAt = source["occurredAt"];
	        this.direction = source["direction"];
	        this.verification = source["verification"];
	        this.source = source["source"];
	        this.note = source["note"];
	        this.edited = source["edited"];
	        this.updatedAt = source["updatedAt"];
	        this.unlinked = source["unlinked"];
	        this.deleted = source["deleted"];
	        this.deletedAt = source["deletedAt"];
	        this.deletedBy = source["deletedBy"];
	        this.deleteReason = source["deleteReason"];
	    }
	}
	export class PunchChange {
	    id: number;
	    punchId: number;
	    action: string;
	    reason: string;
	    changedBy: string;
	    beforeJson: string;
	    afterJson: string;
	    changedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new PunchChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.punchId = source["punchId"];
	        this.action = source["action"];
	        this.reason = source["reason"];
	        this.changedBy = source["changedBy"];
	        this.beforeJson = source["beforeJson"];
	        this.afterJson = source["afterJson"];
	        this.changedAt = source["changedAt"];
	    }
	}
	export class PunchFilter {
	    from: string;
	    to: string;
	    employeeId: string;
	    deviceId: number;
	    query: string;
	    cursor: number;
	    limit: number;
	    showDeleted?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PunchFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.employeeId = source["employeeId"];
	        this.deviceId = source["deviceId"];
	        this.query = source["query"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	        this.showDeleted = source["showDeleted"];
	    }
	}
	export class PunchInput {
	    id: number;
	    employeeId: string;
	    deviceId: number;
	    occurredAt: string;
	    direction: string;
	    verification: string;
	    note: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new PunchInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.employeeId = source["employeeId"];
	        this.deviceId = source["deviceId"];
	        this.occurredAt = source["occurredAt"];
	        this.direction = source["direction"];
	        this.verification = source["verification"];
	        this.note = source["note"];
	        this.reason = source["reason"];
	    }
	}
	export class PunchPage {
	    items: Punch[];
	    nextCursor: number;
	    total: number;
	    unlinked: number;
	
	    static createFrom(source: any = {}) {
	        return new PunchPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], Punch);
	        this.nextCursor = source["nextCursor"];
	        this.total = source["total"];
	        this.unlinked = source["unlinked"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SyncResult {
	    deviceId: number;
	    read: number;
	    skipped: number;
	    imported: number;
	    ignored: number;
	    unlinked: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new SyncResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.read = source["read"];
	        this.skipped = source["skipped"];
	        this.imported = source["imported"];
	        this.ignored = source["ignored"];
	        this.unlinked = source["unlinked"];
	        this.message = source["message"];
	    }
	}
	export class WorkPolicy {
	    sector: string;
	    weeklyMinutes: number;
	    dayStart: string;
	    dayEnd: string;
	    breakMinutes: number;
	    graceMinutes: number;
	    dayPremiumBasisPoints: number;
	    nightPremiumBasisPoints: number;
	    restDayPremiumBasisPoints: number;
	    restNightPremiumBasisPoints: number;
	    rulesVersion: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkPolicy(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sector = source["sector"];
	        this.weeklyMinutes = source["weeklyMinutes"];
	        this.dayStart = source["dayStart"];
	        this.dayEnd = source["dayEnd"];
	        this.breakMinutes = source["breakMinutes"];
	        this.graceMinutes = source["graceMinutes"];
	        this.dayPremiumBasisPoints = source["dayPremiumBasisPoints"];
	        this.nightPremiumBasisPoints = source["nightPremiumBasisPoints"];
	        this.restDayPremiumBasisPoints = source["restDayPremiumBasisPoints"];
	        this.restNightPremiumBasisPoints = source["restNightPremiumBasisPoints"];
	        this.rulesVersion = source["rulesVersion"];
	    }
	}

}

export namespace auth {
	
	export class CreateInput {
	    username: string;
	    displayName: string;
	    password: string;
	    role: string;
	    allowedModules?: string[];
	    siteIds?: string[];
	
	    static createFrom(source: any = {}) {
	        return new CreateInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.displayName = source["displayName"];
	        this.password = source["password"];
	        this.role = source["role"];
	        this.allowedModules = source["allowedModules"];
	        this.siteIds = source["siteIds"];
	    }
	}
	export class User {
	    id: number;
	    username: string;
	    displayName: string;
	    role: string;
	    enabled: boolean;
	    paused: boolean;
	    allowedModules: string[];
	    siteIds: string[];
	    createdAt: string;
	    lastLoginAt: string;
	    managedByMain: boolean;
	    mustChangePassword: boolean;
	    language: string;
	
	    static createFrom(source: any = {}) {
	        return new User(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.username = source["username"];
	        this.displayName = source["displayName"];
	        this.role = source["role"];
	        this.enabled = source["enabled"];
	        this.paused = source["paused"];
	        this.allowedModules = source["allowedModules"];
	        this.siteIds = source["siteIds"];
	        this.createdAt = source["createdAt"];
	        this.lastLoginAt = source["lastLoginAt"];
	        this.managedByMain = source["managedByMain"];
	        this.mustChangePassword = source["mustChangePassword"];
	        this.language = source["language"];
	    }
	}

}

export namespace cnss {
	
	export class PreEstablishedLine {
	    cnss: string;
	    name: string;
	    employeeId?: string;
	    reason: string;
	    situation: string;
	
	    static createFrom(source: any = {}) {
	        return new PreEstablishedLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cnss = source["cnss"];
	        this.name = source["name"];
	        this.employeeId = source["employeeId"];
	        this.reason = source["reason"];
	        this.situation = source["situation"];
	    }
	}

}

export namespace exporter {
	
	export class BundleEntry {
	    period: string;
	    name: string;
	    recordCount: number;
	    totalCentimes: number;
	
	    static createFrom(source: any = {}) {
	        return new BundleEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.name = source["name"];
	        this.recordCount = source["recordCount"];
	        this.totalCentimes = source["totalCentimes"];
	    }
	}
	export class Company {
	    name: string;
	    affiliateCnss: string;
	    rib: string;
	    participant: string;
	
	    static createFrom(source: any = {}) {
	        return new Company(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.affiliateCnss = source["affiliateCnss"];
	        this.rib = source["rib"];
	        this.participant = source["participant"];
	    }
	}
	export class SageAccount {
	    account: string;
	    tiers: string;
	
	    static createFrom(source: any = {}) {
	        return new SageAccount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.account = source["account"];
	        this.tiers = source["tiers"];
	    }
	}
	export class SageConfig {
	    journalCode: string;
	    accountLength: number;
	    decimalComma: boolean;
	    includeHeader: boolean;
	    utf8: boolean;
	    netPerEmployee: boolean;
	    gross: SageAccount;
	    employerSocial: SageAccount;
	    netPay: SageAccount;
	    advances: SageAccount;
	    cnss: SageAccount;
	    amo: SageAccount;
	    cimr: SageAccount;
	    mutuelle: SageAccount;
	    incomeTax: SageAccount;
	    otherDeductions: SageAccount;
	    suspense: SageAccount;
	    sectionByCostCenter: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SageConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.journalCode = source["journalCode"];
	        this.accountLength = source["accountLength"];
	        this.decimalComma = source["decimalComma"];
	        this.includeHeader = source["includeHeader"];
	        this.utf8 = source["utf8"];
	        this.netPerEmployee = source["netPerEmployee"];
	        this.gross = this.convertValues(source["gross"], SageAccount);
	        this.employerSocial = this.convertValues(source["employerSocial"], SageAccount);
	        this.netPay = this.convertValues(source["netPay"], SageAccount);
	        this.advances = this.convertValues(source["advances"], SageAccount);
	        this.cnss = this.convertValues(source["cnss"], SageAccount);
	        this.amo = this.convertValues(source["amo"], SageAccount);
	        this.cimr = this.convertValues(source["cimr"], SageAccount);
	        this.mutuelle = this.convertValues(source["mutuelle"], SageAccount);
	        this.incomeTax = this.convertValues(source["incomeTax"], SageAccount);
	        this.otherDeductions = this.convertValues(source["otherDeductions"], SageAccount);
	        this.suspense = this.convertValues(source["suspense"], SageAccount);
	        this.sectionByCostCenter = source["sectionByCostCenter"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Warning {
	    employeeId?: string;
	    employee?: string;
	    field: string;
	    message: string;
	    action: string;
	
	    static createFrom(source: any = {}) {
	        return new Warning(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.employee = source["employee"];
	        this.field = source["field"];
	        this.message = source["message"];
	        this.action = source["action"];
	    }
	}
	export class StreamResult {
	    recordCount: number;
	    totalCentimes: number;
	    fileCount: number;
	    contract: string;
	    skippedCount: number;
	    warnings: Warning[];
	
	    static createFrom(source: any = {}) {
	        return new StreamResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recordCount = source["recordCount"];
	        this.totalCentimes = source["totalCentimes"];
	        this.fileCount = source["fileCount"];
	        this.contract = source["contract"];
	        this.skippedCount = source["skippedCount"];
	        this.warnings = this.convertValues(source["warnings"], Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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

export namespace hrdocs {
	
	export class Document {
	    title: string;
	    html: string;
	
	    static createFrom(source: any = {}) {
	        return new Document(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.html = source["html"];
	    }
	}
	export class FrameColumn {
	    weight: number;
	    html: string;
	
	    static createFrom(source: any = {}) {
	        return new FrameColumn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.weight = source["weight"];
	        this.html = source["html"];
	    }
	}
	export class FrameItem {
	    id: string;
	    kind: string;
	    anchor: string;
	    x: number;
	    y: number;
	    w: number;
	    h: number;
	    z: number;
	    html?: string;
	    columns?: FrameColumn[];
	    padding?: number;
	    valign?: string;
	    border?: number;
	    borderColor?: string;
	    background?: string;
	    image?: string;
	    keepRatio?: boolean;
	    cropTop?: number;
	    cropRight?: number;
	    cropBottom?: number;
	    cropLeft?: number;
	    color?: string;
	    thickness?: number;
	    orientation?: string;
	
	    static createFrom(source: any = {}) {
	        return new FrameItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.anchor = source["anchor"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.w = source["w"];
	        this.h = source["h"];
	        this.z = source["z"];
	        this.html = source["html"];
	        this.columns = this.convertValues(source["columns"], FrameColumn);
	        this.padding = source["padding"];
	        this.valign = source["valign"];
	        this.border = source["border"];
	        this.borderColor = source["borderColor"];
	        this.background = source["background"];
	        this.image = source["image"];
	        this.keepRatio = source["keepRatio"];
	        this.cropTop = source["cropTop"];
	        this.cropRight = source["cropRight"];
	        this.cropBottom = source["cropBottom"];
	        this.cropLeft = source["cropLeft"];
	        this.color = source["color"];
	        this.thickness = source["thickness"];
	        this.orientation = source["orientation"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Frame {
	    heightMm: number;
	    items: FrameItem[];
	
	    static createFrom(source: any = {}) {
	        return new Frame(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.heightMm = source["heightMm"];
	        this.items = this.convertValues(source["items"], FrameItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class Frames {
	    enabled: boolean;
	    firstPageDifferent: boolean;
	    header: Frame;
	    footer: Frame;
	    firstHeader: Frame;
	    firstFooter: Frame;
	
	    static createFrom(source: any = {}) {
	        return new Frames(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.firstPageDifferent = source["firstPageDifferent"];
	        this.header = this.convertValues(source["header"], Frame);
	        this.footer = this.convertValues(source["footer"], Frame);
	        this.firstHeader = this.convertValues(source["firstHeader"], Frame);
	        this.firstFooter = this.convertValues(source["firstFooter"], Frame);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Signatory {
	    id: string;
	    name: string;
	    title: string;
	    imagePng: string;
	
	    static createFrom(source: any = {}) {
	        return new Signatory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.title = source["title"];
	        this.imagePng = source["imagePng"];
	    }
	}
	export class Letterhead {
	    logoPng: string;
	    logoPosition: string;
	    tagline: string;
	    legalForm: string;
	    capital: string;
	    phone: string;
	    email: string;
	    website: string;
	    footerLine: string;
	    hideFooter: boolean;
	    onPayslips: boolean;
	    layout?: Frames;
	    stampPng?: string;
	    signatories?: Signatory[];
	
	    static createFrom(source: any = {}) {
	        return new Letterhead(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.logoPng = source["logoPng"];
	        this.logoPosition = source["logoPosition"];
	        this.tagline = source["tagline"];
	        this.legalForm = source["legalForm"];
	        this.capital = source["capital"];
	        this.phone = source["phone"];
	        this.email = source["email"];
	        this.website = source["website"];
	        this.footerLine = source["footerLine"];
	        this.hideFooter = source["hideFooter"];
	        this.onPayslips = source["onPayslips"];
	        this.layout = this.convertValues(source["layout"], Frames);
	        this.stampPng = source["stampPng"];
	        this.signatories = this.convertValues(source["signatories"], Signatory);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PageSetup {
	    marginTop: number;
	    marginRight: number;
	    marginBottom: number;
	    marginLeft: number;
	    landscape: boolean;
	    hideHeader: boolean;
	    hideFooter: boolean;
	    fontFamily: string;
	    fontSize: number;
	    lineHeight: number;
	
	    static createFrom(source: any = {}) {
	        return new PageSetup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.marginTop = source["marginTop"];
	        this.marginRight = source["marginRight"];
	        this.marginBottom = source["marginBottom"];
	        this.marginLeft = source["marginLeft"];
	        this.landscape = source["landscape"];
	        this.hideHeader = source["hideHeader"];
	        this.hideFooter = source["hideFooter"];
	        this.fontFamily = source["fontFamily"];
	        this.fontSize = source["fontSize"];
	        this.lineHeight = source["lineHeight"];
	    }
	}
	export class PayslipCumuls {
	    gross: number;
	    netTaxable: number;
	    employeeSocial: number;
	    cnssBase: number;
	    incomeTax: number;
	    familyRelief: number;
	    daysWorked: number;
	    netPay: number;
	
	    static createFrom(source: any = {}) {
	        return new PayslipCumuls(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.gross = source["gross"];
	        this.netTaxable = source["netTaxable"];
	        this.employeeSocial = source["employeeSocial"];
	        this.cnssBase = source["cnssBase"];
	        this.incomeTax = source["incomeTax"];
	        this.familyRelief = source["familyRelief"];
	        this.daysWorked = source["daysWorked"];
	        this.netPay = source["netPay"];
	    }
	}
	export class PayslipCumulsRow {
	    label: string;
	    cumuls: PayslipCumuls;
	    days: number;
	
	    static createFrom(source: any = {}) {
	        return new PayslipCumulsRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.cumuls = this.convertValues(source["cumuls"], PayslipCumuls);
	        this.days = source["days"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PayslipLine {
	    code: string;
	    label: string;
	    number?: string;
	    base?: number;
	    rate?: string;
	    gain?: number;
	    deduction?: number;
	    employerRate?: string;
	    employer?: number;
	    total?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PayslipLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.label = source["label"];
	        this.number = source["number"];
	        this.base = source["base"];
	        this.rate = source["rate"];
	        this.gain = source["gain"];
	        this.deduction = source["deduction"];
	        this.employerRate = source["employerRate"];
	        this.employer = source["employer"];
	        this.total = source["total"];
	    }
	}
	export class PayslipView {
	    from: string;
	    to: string;
	    monthLabel: string;
	    lines: PayslipLine[];
	    cumuls: PayslipCumulsRow[];
	    netPay: number;
	    partial: boolean;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new PayslipView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.monthLabel = source["monthLabel"];
	        this.lines = this.convertValues(source["lines"], PayslipLine);
	        this.cumuls = this.convertValues(source["cumuls"], PayslipCumulsRow);
	        this.netPay = source["netPay"];
	        this.partial = source["partial"];
	        this.note = source["note"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Placeholder {
	    key: string;
	    label: string;
	    example: string;
	    category: string;
	    block: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Placeholder(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.example = source["example"];
	        this.category = source["category"];
	        this.block = source["block"];
	    }
	}
	export class STCInput {
	    hireDate: string;
	    exitDate: string;
	    reason: string;
	    monthlyGrossCentimes: number;
	    daysWorkedLastMonth: number;
	    remainingLeaveDays: number;
	    noticeDaysPaid: number;
	    otherCentimes: number;
	    advancesCentimes: number;
	
	    static createFrom(source: any = {}) {
	        return new STCInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hireDate = source["hireDate"];
	        this.exitDate = source["exitDate"];
	        this.reason = source["reason"];
	        this.monthlyGrossCentimes = source["monthlyGrossCentimes"];
	        this.daysWorkedLastMonth = source["daysWorkedLastMonth"];
	        this.remainingLeaveDays = source["remainingLeaveDays"];
	        this.noticeDaysPaid = source["noticeDaysPaid"];
	        this.otherCentimes = source["otherCentimes"];
	        this.advancesCentimes = source["advancesCentimes"];
	    }
	}
	export class STCResult {
	    seniorityYears: number;
	    seniorityMonths: number;
	    dailyRate: number;
	    hourlyRate: number;
	    lastSalary: number;
	    leaveIndemnity: number;
	    noticeIndemnity: number;
	    severanceHours: number;
	    severanceIndemnity: number;
	    other: number;
	    advances: number;
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new STCResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.seniorityYears = source["seniorityYears"];
	        this.seniorityMonths = source["seniorityMonths"];
	        this.dailyRate = source["dailyRate"];
	        this.hourlyRate = source["hourlyRate"];
	        this.lastSalary = source["lastSalary"];
	        this.leaveIndemnity = source["leaveIndemnity"];
	        this.noticeIndemnity = source["noticeIndemnity"];
	        this.severanceHours = source["severanceHours"];
	        this.severanceIndemnity = source["severanceIndemnity"];
	        this.other = source["other"];
	        this.advances = source["advances"];
	        this.total = source["total"];
	    }
	}
	
	export class Template {
	    id: string;
	    title: string;
	    body: string;
	    format: string;
	    page: PageSetup;
	    needsExitDate: boolean;
	    builtin: boolean;
	    modified: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Template(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.body = source["body"];
	        this.format = source["format"];
	        this.page = this.convertValues(source["page"], PageSetup);
	        this.needsExitDate = source["needsExitDate"];
	        this.builtin = source["builtin"];
	        this.modified = source["modified"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TemplateIssue {
	    placeholder?: string;
	    message: string;
	    warning?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TemplateIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.placeholder = source["placeholder"];
	        this.message = source["message"];
	        this.warning = source["warning"];
	    }
	}

}

export namespace main {
	
	export class AnalyticsExportInput {
	    periods: string[];
	    siteId: string;
	
	    static createFrom(source: any = {}) {
	        return new AnalyticsExportInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.periods = source["periods"];
	        this.siteId = source["siteId"];
	    }
	}
	export class AnalyticsExportResult {
	    path: string;
	    rowCount: number;
	    periodCount: number;
	    warnings: exporter.Warning[];
	
	    static createFrom(source: any = {}) {
	        return new AnalyticsExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.rowCount = source["rowCount"];
	        this.periodCount = source["periodCount"];
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AnnualReminder {
	    employeeId: string;
	    firstName: string;
	    lastName: string;
	    siteId: string;
	    kind: string;
	    year: number;
	    dueDate: string;
	    daysLeft: number;
	    years?: number;
	    rateBp?: number;
	    prevRateBp?: number;
	    snoozedUntil?: string;
	
	    static createFrom(source: any = {}) {
	        return new AnnualReminder(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.siteId = source["siteId"];
	        this.kind = source["kind"];
	        this.year = source["year"];
	        this.dueDate = source["dueDate"];
	        this.daysLeft = source["daysLeft"];
	        this.years = source["years"];
	        this.rateBp = source["rateBp"];
	        this.prevRateBp = source["prevRateBp"];
	        this.snoozedUntil = source["snoozedUntil"];
	    }
	}
	export class AnnualReminderList {
	    today: string;
	    items: AnnualReminder[];
	
	    static createFrom(source: any = {}) {
	        return new AnnualReminderList(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.today = source["today"];
	        this.items = this.convertValues(source["items"], AnnualReminder);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttendanceExportInput {
	    filter: attendance.PunchFilter;
	    columns: string[];
	
	    static createFrom(source: any = {}) {
	        return new AttendanceExportInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.filter = this.convertValues(source["filter"], attendance.PunchFilter);
	        this.columns = source["columns"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttendanceExportResult {
	    path: string;
	    recordCount: number;
	
	    static createFrom(source: any = {}) {
	        return new AttendanceExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.recordCount = source["recordCount"];
	    }
	}
	export class AuthState {
	    setupRequired: boolean;
	    authenticated: boolean;
	    user?: auth.User;
	    sessionEnded?: string;
	
	    static createFrom(source: any = {}) {
	        return new AuthState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.setupRequired = source["setupRequired"];
	        this.authenticated = source["authenticated"];
	        this.user = this.convertValues(source["user"], auth.User);
	        this.sessionEnded = source["sessionEnded"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RestoreGroupView {
	    room: string;
	    label: string;
	    joinPending: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RestoreGroupView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.room = source["room"];
	        this.label = source["label"];
	        this.joinPending = source["joinPending"];
	    }
	}
	export class BackupCandidate {
	    path: string;
	    info: store.BackupInfo;
	    group?: RestoreGroupView;
	
	    static createFrom(source: any = {}) {
	        return new BackupCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.info = this.convertValues(source["info"], store.BackupInfo);
	        this.group = this.convertValues(source["group"], RestoreGroupView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CNSSResult {
	    path: string;
	    imported: number;
	    existingCount: number;
	    entrantCount: number;
	    employeeCount: number;
	    grossCentimes: number;
	    cappedCentimes: number;
	    daysCapped?: string[];
	    warnings: exporter.Warning[];
	    preEstablished: cnss.PreEstablishedLine[];
	
	    static createFrom(source: any = {}) {
	        return new CNSSResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.imported = source["imported"];
	        this.existingCount = source["existingCount"];
	        this.entrantCount = source["entrantCount"];
	        this.employeeCount = source["employeeCount"];
	        this.grossCentimes = source["grossCentimes"];
	        this.cappedCentimes = source["cappedCentimes"];
	        this.daysCapped = source["daysCapped"];
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	        this.preEstablished = this.convertValues(source["preEstablished"], cnss.PreEstablishedLine);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ChangeLogFilter {
	    kind: string;
	    site: string;
	    author: string;
	    limit: number;
	    cursor: string;
	
	    static createFrom(source: any = {}) {
	        return new ChangeLogFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.site = source["site"];
	        this.author = source["author"];
	        this.limit = source["limit"];
	        this.cursor = source["cursor"];
	    }
	}
	export class ChangeLogRow {
	    id: number;
	    seq: number;
	    source: string;
	    kind: string;
	    site: string;
	    entityId: string;
	    author: string;
	    authorLabel: string;
	    at: string;
	    summary: string;
	
	    static createFrom(source: any = {}) {
	        return new ChangeLogRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.seq = source["seq"];
	        this.source = source["source"];
	        this.kind = source["kind"];
	        this.site = source["site"];
	        this.entityId = source["entityId"];
	        this.author = source["author"];
	        this.authorLabel = source["authorLabel"];
	        this.at = source["at"];
	        this.summary = source["summary"];
	    }
	}
	export class CreatedMCPKey {
	    key: store.MCPKey;
	    secret: string;
	
	    static createFrom(source: any = {}) {
	        return new CreatedMCPKey(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = this.convertValues(source["key"], store.MCPKey);
	        this.secret = source["secret"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SQLiteMigration {
	    migratedAt: string;
	    source: string;
	    backup: string;
	    rows: number;
	    tables: Record<string, number>;
	
	    static createFrom(source: any = {}) {
	        return new SQLiteMigration(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.migratedAt = source["migratedAt"];
	        this.source = source["source"];
	        this.backup = source["backup"];
	        this.rows = source["rows"];
	        this.tables = source["tables"];
	    }
	}
	export class DatabaseStatus {
	    engine: string;
	    supervisor: string;
	    port: number;
	    dataDir: string;
	    migration?: SQLiteMigration;
	    legacyServices: string[];
	    notice?: pgserver.Notice;
	    health?: pgserver.Health;
	    legacyFile: string;
	
	    static createFrom(source: any = {}) {
	        return new DatabaseStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.engine = source["engine"];
	        this.supervisor = source["supervisor"];
	        this.port = source["port"];
	        this.dataDir = source["dataDir"];
	        this.migration = this.convertValues(source["migration"], SQLiteMigration);
	        this.legacyServices = source["legacyServices"];
	        this.notice = this.convertValues(source["notice"], pgserver.Notice);
	        this.health = this.convertValues(source["health"], pgserver.Health);
	        this.legacyFile = source["legacyFile"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DocumentTemplateCatalog {
	    templates: hrdocs.Template[];
	    placeholders: hrdocs.Placeholder[];
	    fonts: string[];
	
	    static createFrom(source: any = {}) {
	        return new DocumentTemplateCatalog(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.templates = this.convertValues(source["templates"], hrdocs.Template);
	        this.placeholders = this.convertValues(source["placeholders"], hrdocs.Placeholder);
	        this.fonts = source["fonts"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class EmployeeSaveResult {
	    employee: payroll.Employee;
	    warnings: payroll.ValidationIssue[];
	
	    static createFrom(source: any = {}) {
	        return new EmployeeSaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employee = this.convertValues(source["employee"], payroll.Employee);
	        this.warnings = this.convertValues(source["warnings"], payroll.ValidationIssue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TimelineChange {
	    field: string;
	    before: string;
	    after: string;
	    hidden?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TimelineChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.before = source["before"];
	        this.after = source["after"];
	        this.hidden = source["hidden"];
	    }
	}
	export class TimelineAttendance {
	    source: string;
	    count: number;
	    corrected?: number;
	    first?: string;
	    last?: string;
	    codes?: Record<string, number>;
	
	    static createFrom(source: any = {}) {
	        return new TimelineAttendance(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.count = source["count"];
	        this.corrected = source["corrected"];
	        this.first = source["first"];
	        this.last = source["last"];
	        this.codes = source["codes"];
	    }
	}
	export class TimelineLeave {
	    type: string;
	    startDate: string;
	    endDate: string;
	    days: number;
	    status: string;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new TimelineLeave(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.type = source["type"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.days = source["days"];
	        this.status = source["status"];
	        this.note = source["note"];
	    }
	}
	export class HRDocumentInput {
	    kind: string;
	    employeeId: string;
	    issueDate: string;
	    exitDate: string;
	    signatoryName: string;
	    signatoryTitle: string;
	    stc?: hrdocs.STCInput;
	
	    static createFrom(source: any = {}) {
	        return new HRDocumentInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.employeeId = source["employeeId"];
	        this.issueDate = source["issueDate"];
	        this.exitDate = source["exitDate"];
	        this.signatoryName = source["signatoryName"];
	        this.signatoryTitle = source["signatoryTitle"];
	        this.stc = this.convertValues(source["stc"], hrdocs.STCInput);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TimelineDocument {
	    kind: string;
	    title: string;
	    lastAction: string;
	    uses: number;
	    input?: HRDocumentInput;
	
	    static createFrom(source: any = {}) {
	        return new TimelineDocument(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.lastAction = source["lastAction"];
	        this.uses = source["uses"];
	        this.input = this.convertValues(source["input"], HRDocumentInput);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TimelineAdvance {
	    advanceCentimes: number;
	    deductions: payroll.PayItem[];
	
	    static createFrom(source: any = {}) {
	        return new TimelineAdvance(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.advanceCentimes = source["advanceCentimes"];
	        this.deductions = this.convertValues(source["deductions"], payroll.PayItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TimelinePayslip {
	    status: string;
	    grossCentimes?: number;
	    netCentimes?: number;
	    result?: payroll.Result;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new TimelinePayslip(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.grossCentimes = source["grossCentimes"];
	        this.netCentimes = source["netCentimes"];
	        this.result = this.convertValues(source["result"], payroll.Result);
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
	export class TimelineItem {
	    id: string;
	    kind: string;
	    at: string;
	    period?: string;
	    actor?: string;
	    payslip?: TimelinePayslip;
	    advance?: TimelineAdvance;
	    document?: TimelineDocument;
	    leave?: TimelineLeave;
	    attendance?: TimelineAttendance;
	    changes?: TimelineChange[];
	    event?: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new TimelineItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.at = source["at"];
	        this.period = source["period"];
	        this.actor = source["actor"];
	        this.payslip = this.convertValues(source["payslip"], TimelinePayslip);
	        this.advance = this.convertValues(source["advance"], TimelineAdvance);
	        this.document = this.convertValues(source["document"], TimelineDocument);
	        this.leave = this.convertValues(source["leave"], TimelineLeave);
	        this.attendance = this.convertValues(source["attendance"], TimelineAttendance);
	        this.changes = this.convertValues(source["changes"], TimelineChange);
	        this.event = source["event"];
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
	export class EmployeeTimeline {
	    employee: payroll.Employee;
	    amountsHidden: boolean;
	    kinds: string[];
	    items: TimelineItem[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new EmployeeTimeline(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employee = this.convertValues(source["employee"], payroll.Employee);
	        this.amountsHidden = source["amountsHidden"];
	        this.kinds = source["kinds"];
	        this.items = this.convertValues(source["items"], TimelineItem);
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
	export class EmployeeTimelineQuery {
	    employeeId: string;
	    kinds: string[];
	    cursor: string;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new EmployeeTimelineQuery(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.kinds = source["kinds"];
	        this.cursor = source["cursor"];
	        this.limit = source["limit"];
	    }
	}
	export class ExportInput {
	    format: string;
	    company: exporter.Company;
	    employees: payroll.Employee[];
	    period: string;
	    executionDate: string;
	    batchNumber: number;
	    startDay?: number;
	    endDay?: number;
	
	    static createFrom(source: any = {}) {
	        return new ExportInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format = source["format"];
	        this.company = this.convertValues(source["company"], exporter.Company);
	        this.employees = this.convertValues(source["employees"], payroll.Employee);
	        this.period = source["period"];
	        this.executionDate = source["executionDate"];
	        this.batchNumber = source["batchNumber"];
	        this.startDay = source["startDay"];
	        this.endDay = source["endDay"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExportPreview {
	    name: string;
	    mediaType: string;
	    contentBase64: string;
	    recordCount: number;
	    totalCentimes: number;
	    contract: string;
	    warnings: exporter.Warning[];
	
	    static createFrom(source: any = {}) {
	        return new ExportPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mediaType = source["mediaType"];
	        this.contentBase64 = source["contentBase64"];
	        this.recordCount = source["recordCount"];
	        this.totalCentimes = source["totalCentimes"];
	        this.contract = source["contract"];
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExportResult {
	    path: string;
	    recordCount: number;
	    totalCentimes: number;
	    contract: string;
	    warnings: exporter.Warning[];
	
	    static createFrom(source: any = {}) {
	        return new ExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.recordCount = source["recordCount"];
	        this.totalCentimes = source["totalCentimes"];
	        this.contract = source["contract"];
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FrontendError {
	    kind: string;
	    component: string;
	    errorType: string;
	    message: string;
	    stack: string;
	
	    static createFrom(source: any = {}) {
	        return new FrontendError(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.component = source["component"];
	        this.errorType = source["errorType"];
	        this.message = source["message"];
	        this.stack = source["stack"];
	    }
	}
	
	export class HourlyPayStatus {
	    blocked: boolean;
	    postes: string[];
	    unread?: boolean;
	    dailyBlocked?: boolean;
	    dailyPostes?: string[];
	
	    static createFrom(source: any = {}) {
	        return new HourlyPayStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.blocked = source["blocked"];
	        this.postes = source["postes"];
	        this.unread = source["unread"];
	        this.dailyBlocked = source["dailyBlocked"];
	        this.dailyPostes = source["dailyPostes"];
	    }
	}
	export class LargeExportInput {
	    format: string;
	    company: exporter.Company;
	    period: string;
	    executionDate: string;
	    batchNumber: number;
	    siteId: string;
	
	    static createFrom(source: any = {}) {
	        return new LargeExportInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format = source["format"];
	        this.company = this.convertValues(source["company"], exporter.Company);
	        this.period = source["period"];
	        this.executionDate = source["executionDate"];
	        this.batchNumber = source["batchNumber"];
	        this.siteId = source["siteId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LetterheadDesigner {
	    fields: hrdocs.Placeholder[];
	    default: hrdocs.Frames;
	
	    static createFrom(source: any = {}) {
	        return new LetterheadDesigner(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fields = this.convertValues(source["fields"], hrdocs.Placeholder);
	        this.default = this.convertValues(source["default"], hrdocs.Frames);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MCPStatus {
	    enabled: boolean;
	    running: boolean;
	    port: number;
	    url: string;
	    error: string;
	    exePath: string;
	    activeKeys: number;
	    scopes: string[];
	    toolCount: number;
	    https: boolean;
	    caPath: string;
	    certTrusted: boolean;
	    certExpires: string;
	
	    static createFrom(source: any = {}) {
	        return new MCPStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.running = source["running"];
	        this.port = source["port"];
	        this.url = source["url"];
	        this.error = source["error"];
	        this.exePath = source["exePath"];
	        this.activeKeys = source["activeKeys"];
	        this.scopes = source["scopes"];
	        this.toolCount = source["toolCount"];
	        this.https = source["https"];
	        this.caPath = source["caPath"];
	        this.certTrusted = source["certTrusted"];
	        this.certExpires = source["certExpires"];
	    }
	}
	export class MatriculeNumbering {
	    scheme: store.MatriculeScheme;
	    syncActive: boolean;
	    sharedLocked: boolean;
	    proposedCode: string;
	    codeConflict: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MatriculeNumbering(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.scheme = this.convertValues(source["scheme"], store.MatriculeScheme);
	        this.syncActive = source["syncActive"];
	        this.sharedLocked = source["sharedLocked"];
	        this.proposedCode = source["proposedCode"];
	        this.codeConflict = source["codeConflict"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MatriculeRenumberPreview {
	    groups: store.RenumberGroup[];
	    skipped: store.RenumberSkip[];
	    changes: number;
	    fingerprint: string;
	    blocked?: string[];
	
	    static createFrom(source: any = {}) {
	        return new MatriculeRenumberPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.groups = this.convertValues(source["groups"], store.RenumberGroup);
	        this.skipped = this.convertValues(source["skipped"], store.RenumberSkip);
	        this.changes = source["changes"];
	        this.fingerprint = source["fingerprint"];
	        this.blocked = source["blocked"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MatriculeRenumberResult {
	    changes: number;
	    sites: string[];
	
	    static createFrom(source: any = {}) {
	        return new MatriculeRenumberResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.changes = source["changes"];
	        this.sites = source["sites"];
	    }
	}
	export class MultiPeriodExportInput {
	    format: string;
	    company: exporter.Company;
	    periods: string[];
	    batchNumber: number;
	    siteId: string;
	
	    static createFrom(source: any = {}) {
	        return new MultiPeriodExportInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format = source["format"];
	        this.company = this.convertValues(source["company"], exporter.Company);
	        this.periods = source["periods"];
	        this.batchNumber = source["batchNumber"];
	        this.siteId = source["siteId"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MultiPeriodExportResult {
	    path: string;
	    recordCount: number;
	    totalCentimes: number;
	    fileCount: number;
	    contract: string;
	    entries: exporter.BundleEntry[];
	    warnings: exporter.Warning[];
	
	    static createFrom(source: any = {}) {
	        return new MultiPeriodExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.recordCount = source["recordCount"];
	        this.totalCentimes = source["totalCentimes"];
	        this.fileCount = source["fileCount"];
	        this.contract = source["contract"];
	        this.entries = this.convertValues(source["entries"], exporter.BundleEntry);
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PDFFile {
	    name: string;
	    title: string;
	    pdfBase64: string;
	    pages: number;
	    warnings?: exporter.Warning[];
	
	    static createFrom(source: any = {}) {
	        return new PDFFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.title = source["title"];
	        this.pdfBase64 = source["pdfBase64"];
	        this.pages = source["pages"];
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PayslipExportRequest {
	    period: string;
	    employeeIds: string[];
	    zip: boolean;
	    startDay?: number;
	    endDay?: number;
	
	    static createFrom(source: any = {}) {
	        return new PayslipExportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.employeeIds = source["employeeIds"];
	        this.zip = source["zip"];
	        this.startDay = source["startDay"];
	        this.endDay = source["endDay"];
	    }
	}
	export class PeriodPayrollIssue {
	    employeeId: string;
	    field: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PeriodPayrollIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.field = source["field"];
	        this.message = source["message"];
	    }
	}
	export class PeriodPayrollLine {
	    employeeId: string;
	    name: string;
	    siteId: string;
	    paymentMethod: string;
	    daysWorked: number;
	    gross: number;
	    employeeCnss: number;
	    employeeAmo: number;
	    incomeTax: number;
	    advance: number;
	    netPay: number;
	    employerCost: number;
	
	    static createFrom(source: any = {}) {
	        return new PeriodPayrollLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.name = source["name"];
	        this.siteId = source["siteId"];
	        this.paymentMethod = source["paymentMethod"];
	        this.daysWorked = source["daysWorked"];
	        this.gross = source["gross"];
	        this.employeeCnss = source["employeeCnss"];
	        this.employeeAmo = source["employeeAmo"];
	        this.incomeTax = source["incomeTax"];
	        this.advance = source["advance"];
	        this.netPay = source["netPay"];
	        this.employerCost = source["employerCost"];
	    }
	}
	export class PeriodPayroll {
	    period: string;
	    siteId: string;
	    employeeCount: number;
	    grossTotal: number;
	    netTotal: number;
	    employeeSocialTotal: number;
	    incomeTaxTotal: number;
	    employerChargesTotal: number;
	    employerCostTotal: number;
	    transferNetTotal: number;
	    cashNetTotal: number;
	    rulesVersion: string;
	    lines: PeriodPayrollLine[];
	    issues: PeriodPayrollIssue[];
	
	    static createFrom(source: any = {}) {
	        return new PeriodPayroll(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.siteId = source["siteId"];
	        this.employeeCount = source["employeeCount"];
	        this.grossTotal = source["grossTotal"];
	        this.netTotal = source["netTotal"];
	        this.employeeSocialTotal = source["employeeSocialTotal"];
	        this.incomeTaxTotal = source["incomeTaxTotal"];
	        this.employerChargesTotal = source["employerChargesTotal"];
	        this.employerCostTotal = source["employerCostTotal"];
	        this.transferNetTotal = source["transferNetTotal"];
	        this.cashNetTotal = source["cashNetTotal"];
	        this.rulesVersion = source["rulesVersion"];
	        this.lines = this.convertValues(source["lines"], PeriodPayrollLine);
	        this.issues = this.convertValues(source["issues"], PeriodPayrollIssue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class QuinzaineLine {
	    employeeId: string;
	    name: string;
	    siteId: string;
	    paymentMethod: string;
	    firstActive: boolean;
	    firstIsAcompte: boolean;
	    firstNet: number;
	    secondActive: boolean;
	    secondNet: number;
	    monthlyNet: number;
	    employeeCnss: number;
	    employeeAmo: number;
	    incomeTax: number;
	    gross: number;
	
	    static createFrom(source: any = {}) {
	        return new QuinzaineLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.name = source["name"];
	        this.siteId = source["siteId"];
	        this.paymentMethod = source["paymentMethod"];
	        this.firstActive = source["firstActive"];
	        this.firstIsAcompte = source["firstIsAcompte"];
	        this.firstNet = source["firstNet"];
	        this.secondActive = source["secondActive"];
	        this.secondNet = source["secondNet"];
	        this.monthlyNet = source["monthlyNet"];
	        this.employeeCnss = source["employeeCnss"];
	        this.employeeAmo = source["employeeAmo"];
	        this.incomeTax = source["incomeTax"];
	        this.gross = source["gross"];
	    }
	}
	export class PeriodQuinzaine {
	    period: string;
	    siteId: string;
	    scheme: string;
	    employeeCount: number;
	    firstNetTotal: number;
	    secondNetTotal: number;
	    monthlyNetTotal: number;
	    grossTotal: number;
	    incomeTaxTotal: number;
	    rulesVersion: string;
	    lines: QuinzaineLine[];
	    issues: PeriodPayrollIssue[];
	
	    static createFrom(source: any = {}) {
	        return new PeriodQuinzaine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.siteId = source["siteId"];
	        this.scheme = source["scheme"];
	        this.employeeCount = source["employeeCount"];
	        this.firstNetTotal = source["firstNetTotal"];
	        this.secondNetTotal = source["secondNetTotal"];
	        this.monthlyNetTotal = source["monthlyNetTotal"];
	        this.grossTotal = source["grossTotal"];
	        this.incomeTaxTotal = source["incomeTaxTotal"];
	        this.rulesVersion = source["rulesVersion"];
	        this.lines = this.convertValues(source["lines"], QuinzaineLine);
	        this.issues = this.convertValues(source["issues"], PeriodPayrollIssue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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
	    name: string;
	    size: number;
	    mime: string;
	    content: string;
	    tooLarge: boolean;
	    head: string;
	
	    static createFrom(source: any = {}) {
	        return new PickedFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.size = source["size"];
	        this.mime = source["mime"];
	        this.content = source["content"];
	        this.tooLarge = source["tooLarge"];
	        this.head = source["head"];
	    }
	}
	export class PrintOptions {
	    printer: string;
	    copies: number;
	    pageImages: string[];
	
	    static createFrom(source: any = {}) {
	        return new PrintOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.printer = source["printer"];
	        this.copies = source["copies"];
	        this.pageImages = source["pageImages"];
	    }
	}
	export class PrinterState {
	    printers: printing.Printer[];
	    defaultPrinter: string;
	    configured: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PrinterState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.printers = this.convertValues(source["printers"], printing.Printer);
	        this.defaultPrinter = source["defaultPrinter"];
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
	
	export class RelayBackupItem {
	    name: string;
	    size: number;
	    createdAt: number;
	    createdBy: string;
	    automatic: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RelayBackupItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.size = source["size"];
	        this.createdAt = source["createdAt"];
	        this.createdBy = source["createdBy"];
	        this.automatic = source["automatic"];
	    }
	}
	export class RelayBackupListView {
	    backups: RelayBackupItem[];
	    usedBytes: number;
	    quotaBytes: number;
	    canManage: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RelayBackupListView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.backups = this.convertValues(source["backups"], RelayBackupItem);
	        this.usedBytes = source["usedBytes"];
	        this.quotaBytes = source["quotaBytes"];
	        this.canManage = source["canManage"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RelayCreateInput {
	    relayUrl: string;
	    groupLabel: string;
	    instanceLabel: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayCreateInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.relayUrl = source["relayUrl"];
	        this.groupLabel = source["groupLabel"];
	        this.instanceLabel = source["instanceLabel"];
	    }
	}
	export class RelayDeviceAuthorizeInput {
	    deviceId: string;
	    role: string;
	    kind: string;
	    sites: string;
	    confirmNewKeys: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RelayDeviceAuthorizeInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.role = source["role"];
	        this.kind = source["kind"];
	        this.sites = source["sites"];
	        this.confirmNewKeys = source["confirmNewKeys"];
	    }
	}
	export class RelayDeviceRecordView {
	    deviceId: string;
	    label: string;
	    os: string;
	    firstSeen: number;
	    lastSeen: number;
	    newKeys: boolean;
	    fingerprint: string;
	    status: string;
	    role: string;
	    sites: string;
	    kind: string;
	    authorizedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new RelayDeviceRecordView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.label = source["label"];
	        this.os = source["os"];
	        this.firstSeen = source["firstSeen"];
	        this.lastSeen = source["lastSeen"];
	        this.newKeys = source["newKeys"];
	        this.fingerprint = source["fingerprint"];
	        this.status = source["status"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.kind = source["kind"];
	        this.authorizedAt = source["authorizedAt"];
	    }
	}
	export class RelayJoinPreview {
	    employees: number;
	    periods: number;
	    payrollEntries: number;
	    navette: number;
	    leaves: number;
	    punches: number;
	    talents: number;
	    sites: store.JoinSiteCount[];
	    hasData: boolean;
	    kind: string;
	    relayHost: string;
	    needsChoice: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RelayJoinPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employees = source["employees"];
	        this.periods = source["periods"];
	        this.payrollEntries = source["payrollEntries"];
	        this.navette = source["navette"];
	        this.leaves = source["leaves"];
	        this.punches = source["punches"];
	        this.talents = source["talents"];
	        this.sites = this.convertValues(source["sites"], store.JoinSiteCount);
	        this.hasData = source["hasData"];
	        this.kind = source["kind"];
	        this.relayHost = source["relayHost"];
	        this.needsChoice = source["needsChoice"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RelayDeviceView {
	    deviceId: string;
	    os: string;
	    label: string;
	    fingerprint: string;
	    status: string;
	    kind: string;
	    role: string;
	    sites: string;
	    preview?: RelayJoinPreview;
	
	    static createFrom(source: any = {}) {
	        return new RelayDeviceView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.os = source["os"];
	        this.label = source["label"];
	        this.fingerprint = source["fingerprint"];
	        this.status = source["status"];
	        this.kind = source["kind"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.preview = this.convertValues(source["preview"], RelayJoinPreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RelayInvite {
	    token: string;
	    kind: string;
	    role: string;
	    sites: string;
	    maxUses: number;
	    expiresAt: number;
	
	    static createFrom(source: any = {}) {
	        return new RelayInvite(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.kind = source["kind"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.maxUses = source["maxUses"];
	        this.expiresAt = source["expiresAt"];
	    }
	}
	export class RelayInviteInput {
	    kind: string;
	    role: string;
	    sites: string[];
	    maxUses: number;
	    ttlHours: number;
	
	    static createFrom(source: any = {}) {
	        return new RelayInviteInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.maxUses = source["maxUses"];
	        this.ttlHours = source["ttlHours"];
	    }
	}
	export class RelayJoinInput {
	    token: string;
	    instanceLabel: string;
	    mode: string;
	    targetSiteId: string;
	    targetSiteName: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayJoinInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.token = source["token"];
	        this.instanceLabel = source["instanceLabel"];
	        this.mode = source["mode"];
	        this.targetSiteId = source["targetSiteId"];
	        this.targetSiteName = source["targetSiteName"];
	    }
	}
	
	export class RelayJoinView {
	    mode: string;
	    phase: string;
	    safetySnapshot: string;
	    parkedSnapshot: string;
	    report?: store.JoinMergeReport;
	    cleared?: store.JoinClearResult;
	    unpublished: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayJoinView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.phase = source["phase"];
	        this.safetySnapshot = source["safetySnapshot"];
	        this.parkedSnapshot = source["parkedSnapshot"];
	        this.report = this.convertValues(source["report"], store.JoinMergeReport);
	        this.cleared = this.convertValues(source["cleared"], store.JoinClearResult);
	        this.unpublished = source["unpublished"];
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
	export class RelayKeyAlert {
	    kind: string;
	    kid: string;
	    label: string;
	    oldKid?: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayKeyAlert(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.kid = source["kid"];
	        this.label = source["label"];
	        this.oldKid = source["oldKid"];
	    }
	}
	export class RelayKeyRestoreInput {
	    relayUrl: string;
	    room: string;
	    passphrase: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayKeyRestoreInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.relayUrl = source["relayUrl"];
	        this.room = source["room"];
	        this.passphrase = source["passphrase"];
	    }
	}
	export class RelayMemberView {
	    kid: string;
	    label: string;
	    role: string;
	    sites: string;
	    status: string;
	    kind: string;
	    joinedAt: number;
	    lastSeenAt: number;
	    isSelf: boolean;
	    verified: boolean;
	    newDevice: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RelayMemberView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kid = source["kid"];
	        this.label = source["label"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.status = source["status"];
	        this.kind = source["kind"];
	        this.joinedAt = source["joinedAt"];
	        this.lastSeenAt = source["lastSeenAt"];
	        this.isSelf = source["isSelf"];
	        this.verified = source["verified"];
	        this.newDevice = source["newDevice"];
	    }
	}
	export class RelayRegrantInput {
	    kid: string;
	    sites: string[];
	
	    static createFrom(source: any = {}) {
	        return new RelayRegrantInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kid = source["kid"];
	        this.sites = source["sites"];
	    }
	}
	export class RelayRestoreResult {
	    path: string;
	    safetyPath: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayRestoreResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.safetyPath = source["safetyPath"];
	    }
	}
	export class RelaySafetyView {
	    kid: string;
	    label: string;
	    number: string;
	    verified: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RelaySafetyView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kid = source["kid"];
	        this.label = source["label"];
	        this.number = source["number"];
	        this.verified = source["verified"];
	    }
	}
	export class RelayStatusView {
	    configured: boolean;
	    enabled: boolean;
	    connected: boolean;
	    state: string;
	    membership: string;
	    relayUrl: string;
	    room: string;
	    roomLabel: string;
	    kid: string;
	    label: string;
	    role: string;
	    sites: string;
	    isOwner: boolean;
	    epoch: number;
	    lastSeq: number;
	    headSeq: number;
	    pending: number;
	    skipped: number;
	    lastError: string;
	    clockWarning?: string;
	    lastSyncAt: string;
	    rateLimitBps: number;
	    tokenMaxUses: number;
	    backupEnabled: boolean;
	    backupQuotaBytes: number;
	    backupUsedBytes: number;
	    ownerOnlyAdmit: boolean;
	    dailyBackup: boolean;
	    lastBackupAt: string;
	    protocol: number;
	    kind: string;
	    // Go type: relaysync
	    limits: any;
	    // Go type: relaysync
	    usage: any;
	    backfilling: boolean;
	    lastKeyBackupAt: string;
	    rotateEveryDays: number;
	    epochSince: number;
	    defaultRelayUrl: string;
	    contactEmail: string;
	    testMode: boolean;
	    testModeExpiresAt: number;
	    testCoordinators: string[];
	    keyAlerts: RelayKeyAlert[];
	    join?: RelayJoinView;
	
	    static createFrom(source: any = {}) {
	        return new RelayStatusView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.enabled = source["enabled"];
	        this.connected = source["connected"];
	        this.state = source["state"];
	        this.membership = source["membership"];
	        this.relayUrl = source["relayUrl"];
	        this.room = source["room"];
	        this.roomLabel = source["roomLabel"];
	        this.kid = source["kid"];
	        this.label = source["label"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.isOwner = source["isOwner"];
	        this.epoch = source["epoch"];
	        this.lastSeq = source["lastSeq"];
	        this.headSeq = source["headSeq"];
	        this.pending = source["pending"];
	        this.skipped = source["skipped"];
	        this.lastError = source["lastError"];
	        this.clockWarning = source["clockWarning"];
	        this.lastSyncAt = source["lastSyncAt"];
	        this.rateLimitBps = source["rateLimitBps"];
	        this.tokenMaxUses = source["tokenMaxUses"];
	        this.backupEnabled = source["backupEnabled"];
	        this.backupQuotaBytes = source["backupQuotaBytes"];
	        this.backupUsedBytes = source["backupUsedBytes"];
	        this.ownerOnlyAdmit = source["ownerOnlyAdmit"];
	        this.dailyBackup = source["dailyBackup"];
	        this.lastBackupAt = source["lastBackupAt"];
	        this.protocol = source["protocol"];
	        this.kind = source["kind"];
	        this.limits = this.convertValues(source["limits"], null);
	        this.usage = this.convertValues(source["usage"], null);
	        this.backfilling = source["backfilling"];
	        this.lastKeyBackupAt = source["lastKeyBackupAt"];
	        this.rotateEveryDays = source["rotateEveryDays"];
	        this.epochSince = source["epochSince"];
	        this.defaultRelayUrl = source["defaultRelayUrl"];
	        this.contactEmail = source["contactEmail"];
	        this.testMode = source["testMode"];
	        this.testModeExpiresAt = source["testModeExpiresAt"];
	        this.testCoordinators = source["testCoordinators"];
	        this.keyAlerts = this.convertValues(source["keyAlerts"], RelayKeyAlert);
	        this.join = this.convertValues(source["join"], RelayJoinView);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RemoteUserInput {
	    targetKid: string;
	    op: string;
	    username: string;
	    displayName: string;
	    role: string;
	    enabled: boolean;
	    paused: boolean;
	    allowedModules: string[];
	    siteIds: string[];
	
	    static createFrom(source: any = {}) {
	        return new RemoteUserInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.targetKid = source["targetKid"];
	        this.op = source["op"];
	        this.username = source["username"];
	        this.displayName = source["displayName"];
	        this.role = source["role"];
	        this.enabled = source["enabled"];
	        this.paused = source["paused"];
	        this.allowedModules = source["allowedModules"];
	        this.siteIds = source["siteIds"];
	    }
	}
	export class RemoteUserResult {
	    commandId: string;
	    temporaryPassword?: string;
	
	    static createFrom(source: any = {}) {
	        return new RemoteUserResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.commandId = source["commandId"];
	        this.temporaryPassword = source["temporaryPassword"];
	    }
	}
	export class RemoteUserSite {
	    kid: string;
	    label: string;
	    role: string;
	    sites: string;
	    status: string;
	    published: boolean;
	    publishedAt: string;
	    users: store.DirectoryUser[];
	
	    static createFrom(source: any = {}) {
	        return new RemoteUserSite(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kid = source["kid"];
	        this.label = source["label"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.status = source["status"];
	        this.published = source["published"];
	        this.publishedAt = source["publishedAt"];
	        this.users = this.convertValues(source["users"], store.DirectoryUser);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RemoteUsersView {
	    isMain: boolean;
	    reason?: string;
	    sites: RemoteUserSite[];
	    audit: store.UserAdminAuditEntry[];
	
	    static createFrom(source: any = {}) {
	        return new RemoteUsersView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.isMain = source["isMain"];
	        this.reason = source["reason"];
	        this.sites = this.convertValues(source["sites"], RemoteUserSite);
	        this.audit = this.convertValues(source["audit"], store.UserAdminAuditEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ResetResult {
	    snapshot: string;
	    dir: string;
	
	    static createFrom(source: any = {}) {
	        return new ResetResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.snapshot = source["snapshot"];
	        this.dir = source["dir"];
	    }
	}
	export class RestorableSnapshot {
	    name: string;
	    reason: string;
	    createdAt: string;
	    employees: number;
	    periods: number;
	    lastMonth: string;
	    dir: string;
	    emptyDatabase: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RestorableSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.reason = source["reason"];
	        this.createdAt = source["createdAt"];
	        this.employees = source["employees"];
	        this.periods = source["periods"];
	        this.lastMonth = source["lastMonth"];
	        this.dir = source["dir"];
	        this.emptyDatabase = source["emptyDatabase"];
	    }
	}
	
	
	export class SavedFile {
	    path: string;
	    warnings?: exporter.Warning[];
	
	    static createFrom(source: any = {}) {
	        return new SavedFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.warnings = this.convertValues(source["warnings"], exporter.Warning);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SignedDocumentResult {
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new SignedDocumentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	    }
	}
	export class SiteTokenCheck {
	    status: string;
	    message: string;
	    checkedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new SiteTokenCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.message = source["message"];
	        this.checkedAt = source["checkedAt"];
	    }
	}
	export class SnapshotStatusView {
	    dir: string;
	    snapshots: store.Snapshot[];
	    totalSize: number;
	    lastAttemptAt: string;
	    lastSuccessAt: string;
	    lastError: string;
	    lastErrorAt: string;
	    failed: boolean;
	    stale: boolean;
	    keepDaily: number;
	    keepDays: number;
	    inProgress: boolean;
	    limitBytes: number;
	    defaultLimit: number;
	    minLimit: number;
	    overLimit: boolean;
	    daysKept: number;
	    lastSkippedAt: string;
	    lastSkippedReason: string;
	    lastSkippedError: string;
	    integrity: string[];
	    emptyWithSnapshot?: store.Snapshot;
	
	    static createFrom(source: any = {}) {
	        return new SnapshotStatusView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.snapshots = this.convertValues(source["snapshots"], store.Snapshot);
	        this.totalSize = source["totalSize"];
	        this.lastAttemptAt = source["lastAttemptAt"];
	        this.lastSuccessAt = source["lastSuccessAt"];
	        this.lastError = source["lastError"];
	        this.lastErrorAt = source["lastErrorAt"];
	        this.failed = source["failed"];
	        this.stale = source["stale"];
	        this.keepDaily = source["keepDaily"];
	        this.keepDays = source["keepDays"];
	        this.inProgress = source["inProgress"];
	        this.limitBytes = source["limitBytes"];
	        this.defaultLimit = source["defaultLimit"];
	        this.minLimit = source["minLimit"];
	        this.overLimit = source["overLimit"];
	        this.daysKept = source["daysKept"];
	        this.lastSkippedAt = source["lastSkippedAt"];
	        this.lastSkippedReason = source["lastSkippedReason"];
	        this.lastSkippedError = source["lastSkippedError"];
	        this.integrity = source["integrity"];
	        this.emptyWithSnapshot = this.convertValues(source["emptyWithSnapshot"], store.Snapshot);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StartupStatus {
	    phase: string;
	    percent: number;
	    message: string;
	    error?: string;
	    code?: string;
	    attempt: number;
	
	    static createFrom(source: any = {}) {
	        return new StartupStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.phase = source["phase"];
	        this.percent = source["percent"];
	        this.message = source["message"];
	        this.error = source["error"];
	        this.code = source["code"];
	        this.attempt = source["attempt"];
	    }
	}
	export class TalentDocumentInput {
	    kind: string;
	    talentId: string;
	    issueDate: string;
	    signatoryName: string;
	    signatoryTitle: string;
	    appreciation: string;
	
	    static createFrom(source: any = {}) {
	        return new TalentDocumentInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.talentId = source["talentId"];
	        this.issueDate = source["issueDate"];
	        this.signatoryName = source["signatoryName"];
	        this.signatoryTitle = source["signatoryTitle"];
	        this.appreciation = source["appreciation"];
	    }
	}
	export class TalentSaveResult {
	    talent: talents.Talent;
	    warnings: payroll.ValidationIssue[];
	
	    static createFrom(source: any = {}) {
	        return new TalentSaveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.talent = this.convertValues(source["talent"], talents.Talent);
	        this.warnings = this.convertValues(source["warnings"], payroll.ValidationIssue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TalentUpgradeResult {
	    employee: payroll.Employee;
	    warnings: payroll.ValidationIssue[];
	    talent: talents.Talent;
	
	    static createFrom(source: any = {}) {
	        return new TalentUpgradeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employee = this.convertValues(source["employee"], payroll.Employee);
	        this.warnings = this.convertValues(source["warnings"], payroll.ValidationIssue);
	        this.talent = this.convertValues(source["talent"], talents.Talent);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TelemetryChoice {
	    crashReports: boolean;
	    usageStats: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TelemetryChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.crashReports = source["crashReports"];
	        this.usageStats = source["usageStats"];
	    }
	}
	export class TelemetrySettings {
	    crashReports: boolean;
	    usageStats: boolean;
	    decided: boolean;
	    policy: string;
	    installId: string;
	    canEdit: boolean;
	    available: boolean;
	
	    static createFrom(source: any = {}) {
	        return new TelemetrySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.crashReports = source["crashReports"];
	        this.usageStats = source["usageStats"];
	        this.decided = source["decided"];
	        this.policy = source["policy"];
	        this.installId = source["installId"];
	        this.canEdit = source["canEdit"];
	        this.available = source["available"];
	    }
	}
	
	
	
	
	
	
	
	export class UpgradeBackupNotice {
	    version: string;
	    fromVersion: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new UpgradeBackupNotice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.fromVersion = source["fromVersion"];
	        this.path = source["path"];
	    }
	}

}

export namespace osperm {
	
	export class Check {
	    id: string;
	    label: string;
	    status: string;
	    detail: string;
	    actionLabel?: string;
	    canRequest: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.status = source["status"];
	        this.detail = source["detail"];
	        this.actionLabel = source["actionLabel"];
	        this.canRequest = source["canRequest"];
	    }
	}

}

export namespace payroll {
	
	export class PayItem {
	    code: string;
	    label: string;
	    kind: string;
	    amountCentimes: number;
	    taxable: boolean;
	    seniority?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PayItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.label = source["label"];
	        this.kind = source["kind"];
	        this.amountCentimes = source["amountCentimes"];
	        this.taxable = source["taxable"];
	        this.seniority = source["seniority"];
	    }
	}
	export class Employee {
	    id: string;
	    firstName: string;
	    lastName: string;
	    cin: string;
	    cnss: string;
	    rib: string;
	    daysWorked: number;
	    dependants: number;
	    grossCentimes: number;
	    exemptCentimes: number;
	    advanceCentimes: number;
	    hireDate?: string;
	    jobTitle?: string;
	    siteId?: string;
	    department?: string;
	    contractType?: string;
	    birthDate?: string;
	    gender?: string;
	    maritalStatus?: string;
	    childrenCount?: number;
	    address?: string;
	    phone?: string;
	    email?: string;
	    paymentMethod?: string;
	    bankName?: string;
	    mutuelleNumber?: string;
	    cimrNumber?: string;
	    cimrRateBp?: number;
	    restDay?: string;
	    city?: string;
	    category?: string;
	    costCenter?: string;
	    nationality?: string;
	    idDocType?: string;
	    idDocNumber?: string;
	    idDocExpiry?: string;
	    exitDate?: string;
	    exitReason?: string;
	    lastMedicalVisit?: string;
	    personUid?: string;
	    period?: string;
	    baseSalaryCentimes?: number;
	    overtimeHours25?: number;
	    overtimeHours50?: number;
	    overtimeHours100?: number;
	    items?: PayItem[];
	    mutuelleEmployeeCentimes?: number;
	    mutuelleEmployerCentimes?: number;
	    targetNetCentimes?: number;
	    halfDay?: boolean;
	    hourlyPaid?: boolean;
	    hourlyRateCentimes?: number;
	    hoursWorked?: number;
	    dailyPaid?: boolean;
	    dailyRateCentimes?: number;
	    cnssDays?: number;
	    seniorityMode?: string;
	    seniorityOff?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Employee(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.cin = source["cin"];
	        this.cnss = source["cnss"];
	        this.rib = source["rib"];
	        this.daysWorked = source["daysWorked"];
	        this.dependants = source["dependants"];
	        this.grossCentimes = source["grossCentimes"];
	        this.exemptCentimes = source["exemptCentimes"];
	        this.advanceCentimes = source["advanceCentimes"];
	        this.hireDate = source["hireDate"];
	        this.jobTitle = source["jobTitle"];
	        this.siteId = source["siteId"];
	        this.department = source["department"];
	        this.contractType = source["contractType"];
	        this.birthDate = source["birthDate"];
	        this.gender = source["gender"];
	        this.maritalStatus = source["maritalStatus"];
	        this.childrenCount = source["childrenCount"];
	        this.address = source["address"];
	        this.phone = source["phone"];
	        this.email = source["email"];
	        this.paymentMethod = source["paymentMethod"];
	        this.bankName = source["bankName"];
	        this.mutuelleNumber = source["mutuelleNumber"];
	        this.cimrNumber = source["cimrNumber"];
	        this.cimrRateBp = source["cimrRateBp"];
	        this.restDay = source["restDay"];
	        this.city = source["city"];
	        this.category = source["category"];
	        this.costCenter = source["costCenter"];
	        this.nationality = source["nationality"];
	        this.idDocType = source["idDocType"];
	        this.idDocNumber = source["idDocNumber"];
	        this.idDocExpiry = source["idDocExpiry"];
	        this.exitDate = source["exitDate"];
	        this.exitReason = source["exitReason"];
	        this.lastMedicalVisit = source["lastMedicalVisit"];
	        this.personUid = source["personUid"];
	        this.period = source["period"];
	        this.baseSalaryCentimes = source["baseSalaryCentimes"];
	        this.overtimeHours25 = source["overtimeHours25"];
	        this.overtimeHours50 = source["overtimeHours50"];
	        this.overtimeHours100 = source["overtimeHours100"];
	        this.items = this.convertValues(source["items"], PayItem);
	        this.mutuelleEmployeeCentimes = source["mutuelleEmployeeCentimes"];
	        this.mutuelleEmployerCentimes = source["mutuelleEmployerCentimes"];
	        this.targetNetCentimes = source["targetNetCentimes"];
	        this.halfDay = source["halfDay"];
	        this.hourlyPaid = source["hourlyPaid"];
	        this.hourlyRateCentimes = source["hourlyRateCentimes"];
	        this.hoursWorked = source["hoursWorked"];
	        this.dailyPaid = source["dailyPaid"];
	        this.dailyRateCentimes = source["dailyRateCentimes"];
	        this.cnssDays = source["cnssDays"];
	        this.seniorityMode = source["seniorityMode"];
	        this.seniorityOff = source["seniorityOff"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Result {
	    employee: Employee;
	    taxableGross: number;
	    employeeCnss: number;
	    employeeAmo: number;
	    employeeCimr: number;
	    professionalExpense: number;
	    incomeTax: number;
	    netPay: number;
	    employerCnss: number;
	    employerAmo: number;
	    employerCimr: number;
	    familyAllowance: number;
	    trainingTax: number;
	    employerCost: number;
	    seniorityYears: number;
	    seniorityRateBp: number;
	    seniorityWaivedBp?: number;
	    rulesVersion: string;
	    rulesId?: string;
	    rulesWarning?: string;
	    baseProrated: number;
	    overtimePay: number;
	    seniorityBonus: number;
	    seniorityBase?: number;
	    hoursHundredths?: number;
	    taxableGains: number;
	    exemptGains: number;
	    otherDeductions: number;
	    mutuelleEmployee: number;
	    mutuelleEmployer: number;
	    netTaxable: number;
	    familyRelief: number;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employee = this.convertValues(source["employee"], Employee);
	        this.taxableGross = source["taxableGross"];
	        this.employeeCnss = source["employeeCnss"];
	        this.employeeAmo = source["employeeAmo"];
	        this.employeeCimr = source["employeeCimr"];
	        this.professionalExpense = source["professionalExpense"];
	        this.incomeTax = source["incomeTax"];
	        this.netPay = source["netPay"];
	        this.employerCnss = source["employerCnss"];
	        this.employerAmo = source["employerAmo"];
	        this.employerCimr = source["employerCimr"];
	        this.familyAllowance = source["familyAllowance"];
	        this.trainingTax = source["trainingTax"];
	        this.employerCost = source["employerCost"];
	        this.seniorityYears = source["seniorityYears"];
	        this.seniorityRateBp = source["seniorityRateBp"];
	        this.seniorityWaivedBp = source["seniorityWaivedBp"];
	        this.rulesVersion = source["rulesVersion"];
	        this.rulesId = source["rulesId"];
	        this.rulesWarning = source["rulesWarning"];
	        this.baseProrated = source["baseProrated"];
	        this.overtimePay = source["overtimePay"];
	        this.seniorityBonus = source["seniorityBonus"];
	        this.seniorityBase = source["seniorityBase"];
	        this.hoursHundredths = source["hoursHundredths"];
	        this.taxableGains = source["taxableGains"];
	        this.exemptGains = source["exemptGains"];
	        this.otherDeductions = source["otherDeductions"];
	        this.mutuelleEmployee = source["mutuelleEmployee"];
	        this.mutuelleEmployer = source["mutuelleEmployer"];
	        this.netTaxable = source["netTaxable"];
	        this.familyRelief = source["familyRelief"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class BatchResult {
	    rows: Result[];
	    grossTotalCentimes: number;
	    netTotalCentimes: number;
	    employeeSocialTotal: number;
	    incomeTaxTotal: number;
	    employerChargesTotal: number;
	    employerCostCentimes: number;
	    rulesVersion: string;
	    rulesIds?: string[];
	    rulesWarnings?: string[];
	
	    static createFrom(source: any = {}) {
	        return new BatchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rows = this.convertValues(source["rows"], Result);
	        this.grossTotalCentimes = source["grossTotalCentimes"];
	        this.netTotalCentimes = source["netTotalCentimes"];
	        this.employeeSocialTotal = source["employeeSocialTotal"];
	        this.incomeTaxTotal = source["incomeTaxTotal"];
	        this.employerChargesTotal = source["employerChargesTotal"];
	        this.employerCostCentimes = source["employerCostCentimes"];
	        this.rulesVersion = source["rulesVersion"];
	        this.rulesIds = source["rulesIds"];
	        this.rulesWarnings = source["rulesWarnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	export class ValidationIssue {
	    employeeId: string;
	    field: string;
	    message: string;
	    severity: string;
	
	    static createFrom(source: any = {}) {
	        return new ValidationIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.field = source["field"];
	        this.message = source["message"];
	        this.severity = source["severity"];
	    }
	}

}

export namespace pgserver {
	
	export class Health {
	    state: string;
	    message: string;
	    restarts: number;
	    lastRestart?: string;
	    lastError?: string;
	    nextAttempt?: string;
	
	    static createFrom(source: any = {}) {
	        return new Health(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.message = source["message"];
	        this.restarts = source["restarts"];
	        this.lastRestart = source["lastRestart"];
	        this.lastError = source["lastError"];
	        this.nextAttempt = source["nextAttempt"];
	    }
	}
	export class Notice {
	    kind: string;
	    title: string;
	    message: string;
	    source?: string;
	
	    static createFrom(source: any = {}) {
	        return new Notice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.title = source["title"];
	        this.message = source["message"];
	        this.source = source["source"];
	    }
	}

}

export namespace pointerservice {
	
	export class WireGuardConfig {
	    enabled: boolean;
	    address: string;
	    privateKey?: string;
	    peerPublicKey: string;
	    presharedKey?: string;
	    endpoint: string;
	    allowedIPs: string[];
	    persistentKeepaliveSeconds: number;
	    mtu: number;
	
	    static createFrom(source: any = {}) {
	        return new WireGuardConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.address = source["address"];
	        this.privateKey = source["privateKey"];
	        this.peerPublicKey = source["peerPublicKey"];
	        this.presharedKey = source["presharedKey"];
	        this.endpoint = source["endpoint"];
	        this.allowedIPs = source["allowedIPs"];
	        this.persistentKeepaliveSeconds = source["persistentKeepaliveSeconds"];
	        this.mtu = source["mtu"];
	    }
	}
	export class HookConfig {
	    enabled: boolean;
	    bindAddress: string;
	    port: number;
	    allowedNetworks: string[];
	    firewallConsent: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HookConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.bindAddress = source["bindAddress"];
	        this.port = source["port"];
	        this.allowedNetworks = source["allowedNetworks"];
	        this.firewallConsent = source["firewallConsent"];
	    }
	}
	export class Config {
	    hook: HookConfig;
	    wireGuard: WireGuardConfig;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hook = this.convertValues(source["hook"], HookConfig);
	        this.wireGuard = this.convertValues(source["wireGuard"], WireGuardConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConnectivityTestResult {
	    target: string;
	    reachable: boolean;
	    latencyMilliseconds: number;
	    handshakeEstablished: boolean;
	    lastHandshakeAt: string;
	    resolvedEndpoint: string;
	    receivedBytes: number;
	    sentBytes: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectivityTestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.target = source["target"];
	        this.reachable = source["reachable"];
	        this.latencyMilliseconds = source["latencyMilliseconds"];
	        this.handshakeEstablished = source["handshakeEstablished"];
	        this.lastHandshakeAt = source["lastHandshakeAt"];
	        this.resolvedEndpoint = source["resolvedEndpoint"];
	        this.receivedBytes = source["receivedBytes"];
	        this.sentBytes = source["sentBytes"];
	        this.message = source["message"];
	    }
	}
	
	export class Identity {
	    privateKey: string;
	    publicKey: string;
	
	    static createFrom(source: any = {}) {
	        return new Identity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.privateKey = source["privateKey"];
	        this.publicKey = source["publicKey"];
	    }
	}
	export class PublicWireGuardConfig {
	    enabled: boolean;
	    address: string;
	    peerPublicKey: string;
	    endpoint: string;
	    allowedIPs: string[];
	    persistentKeepaliveSeconds: number;
	    mtu: number;
	    hasPrivateKey: boolean;
	    publicKey: string;
	    hasPresharedKey: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PublicWireGuardConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.address = source["address"];
	        this.peerPublicKey = source["peerPublicKey"];
	        this.endpoint = source["endpoint"];
	        this.allowedIPs = source["allowedIPs"];
	        this.persistentKeepaliveSeconds = source["persistentKeepaliveSeconds"];
	        this.mtu = source["mtu"];
	        this.hasPrivateKey = source["hasPrivateKey"];
	        this.publicKey = source["publicKey"];
	        this.hasPresharedKey = source["hasPresharedKey"];
	    }
	}
	export class PublicConfig {
	    hook: HookConfig;
	    wireGuard: PublicWireGuardConfig;
	
	    static createFrom(source: any = {}) {
	        return new PublicConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hook = this.convertValues(source["hook"], HookConfig);
	        this.wireGuard = this.convertValues(source["wireGuard"], PublicWireGuardConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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
	    collectorActive: boolean;
	    wireGuardActive: boolean;
	    wireGuardHandshake: boolean;
	    wireGuardResolvedEndpoint: string;
	    wireGuardLastHandshakeAt: string;
	    wireGuardReceivedBytes: number;
	    wireGuardSentBytes: number;
	    lanAddress: string;
	    tunnelAddress: string;
	    firewallGuidance: string;
	    lastError: string;
	    config: PublicConfig;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.collectorActive = source["collectorActive"];
	        this.wireGuardActive = source["wireGuardActive"];
	        this.wireGuardHandshake = source["wireGuardHandshake"];
	        this.wireGuardResolvedEndpoint = source["wireGuardResolvedEndpoint"];
	        this.wireGuardLastHandshakeAt = source["wireGuardLastHandshakeAt"];
	        this.wireGuardReceivedBytes = source["wireGuardReceivedBytes"];
	        this.wireGuardSentBytes = source["wireGuardSentBytes"];
	        this.lanAddress = source["lanAddress"];
	        this.tunnelAddress = source["tunnelAddress"];
	        this.firewallGuidance = source["firewallGuidance"];
	        this.lastError = source["lastError"];
	        this.config = this.convertValues(source["config"], PublicConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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

export namespace printing {
	
	export class Printer {
	    name: string;
	    systemDefault: boolean;
	    storedDefault: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Printer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.systemDefault = source["systemDefault"];
	        this.storedDefault = source["storedDefault"];
	    }
	}
	export class Request {
	    documentName: string;
	    printer: string;
	    copies: number;
	    pdfBase64: string;
	    pageImages: string[];
	
	    static createFrom(source: any = {}) {
	        return new Request(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.documentName = source["documentName"];
	        this.printer = source["printer"];
	        this.copies = source["copies"];
	        this.pdfBase64 = source["pdfBase64"];
	        this.pageImages = source["pageImages"];
	    }
	}

}

export namespace signing {
	
	export class Template {
	    id: string;
	    name: string;
	    pngBase64: string;
	    x: number;
	    y: number;
	    width: number;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Template(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.pngBase64 = source["pngBase64"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.width = source["width"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}

}

export namespace store {
	
	export class AnnualRow {
	    employeeId: string;
	    lastName: string;
	    firstName: string;
	    cin: string;
	    cnss: string;
	    address: string;
	    year: string;
	    months: number;
	    gross: number;
	    netTaxable: number;
	    employeeSocial: number;
	    cnssBase: number;
	    incomeTax: number;
	    familyRelief: number;
	    daysWorked: number;
	    netPay: number;
	    employerCharges: number;
	    exempt: number;
	    professionalExpense: number;
	
	    static createFrom(source: any = {}) {
	        return new AnnualRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.lastName = source["lastName"];
	        this.firstName = source["firstName"];
	        this.cin = source["cin"];
	        this.cnss = source["cnss"];
	        this.address = source["address"];
	        this.year = source["year"];
	        this.months = source["months"];
	        this.gross = source["gross"];
	        this.netTaxable = source["netTaxable"];
	        this.employeeSocial = source["employeeSocial"];
	        this.cnssBase = source["cnssBase"];
	        this.incomeTax = source["incomeTax"];
	        this.familyRelief = source["familyRelief"];
	        this.daysWorked = source["daysWorked"];
	        this.netPay = source["netPay"];
	        this.employerCharges = source["employerCharges"];
	        this.exempt = source["exempt"];
	        this.professionalExpense = source["professionalExpense"];
	    }
	}
	export class BackupInfo {
	    employees: number;
	    periods: number;
	    lastMonth: string;
	    createdAt: string;
	    users: string[];
	    lastMonthStatus: string;
	    navette: number;
	
	    static createFrom(source: any = {}) {
	        return new BackupInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employees = source["employees"];
	        this.periods = source["periods"];
	        this.lastMonth = source["lastMonth"];
	        this.createdAt = source["createdAt"];
	        this.users = source["users"];
	        this.lastMonthStatus = source["lastMonthStatus"];
	        this.navette = source["navette"];
	    }
	}
	export class Bucket {
	    label: string;
	    count: number;
	    gross: number;
	
	    static createFrom(source: any = {}) {
	        return new Bucket(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.count = source["count"];
	        this.gross = source["gross"];
	    }
	}
	export class CNSSExportSettings {
	    forceFullMonth: boolean;
	    smigFloor: boolean;
	    smigMonthlyCentimes: number;
	    legalSmigMonthlyCentimes: number;
	
	    static createFrom(source: any = {}) {
	        return new CNSSExportSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.forceFullMonth = source["forceFullMonth"];
	        this.smigFloor = source["smigFloor"];
	        this.smigMonthlyCentimes = source["smigMonthlyCentimes"];
	        this.legalSmigMonthlyCentimes = source["legalSmigMonthlyCentimes"];
	    }
	}
	export class CompanySettings {
	    name: string;
	    address: string;
	    city: string;
	    ice: string;
	    if: string;
	    rc: string;
	    patente: string;
	    affiliateCnss: string;
	    rib: string;
	    bankName: string;
	    participant: string;
	    sage: exporter.SageConfig;
	    payFrequency?: string;
	    seniorityBonusOff?: boolean;
	    sageDefaults?: number;
	
	    static createFrom(source: any = {}) {
	        return new CompanySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.address = source["address"];
	        this.city = source["city"];
	        this.ice = source["ice"];
	        this.if = source["if"];
	        this.rc = source["rc"];
	        this.patente = source["patente"];
	        this.affiliateCnss = source["affiliateCnss"];
	        this.rib = source["rib"];
	        this.bankName = source["bankName"];
	        this.participant = source["participant"];
	        this.sage = this.convertValues(source["sage"], exporter.SageConfig);
	        this.payFrequency = source["payFrequency"];
	        this.seniorityBonusOff = source["seniorityBonusOff"];
	        this.sageDefaults = source["sageDefaults"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CreatePeriodInput {
	    period: string;
	    copyFrom: string;
	
	    static createFrom(source: any = {}) {
	        return new CreatePeriodInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.copyFrom = source["copyFrom"];
	    }
	}
	export class Cumuls {
	    year: string;
	    months: number;
	    gross: number;
	    netTaxable: number;
	    employeeSocial: number;
	    cnssBase: number;
	    incomeTax: number;
	    familyRelief: number;
	    daysWorked: number;
	    netPay: number;
	    employerCharges: number;
	
	    static createFrom(source: any = {}) {
	        return new Cumuls(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.year = source["year"];
	        this.months = source["months"];
	        this.gross = source["gross"];
	        this.netTaxable = source["netTaxable"];
	        this.employeeSocial = source["employeeSocial"];
	        this.cnssBase = source["cnssBase"];
	        this.incomeTax = source["incomeTax"];
	        this.familyRelief = source["familyRelief"];
	        this.daysWorked = source["daysWorked"];
	        this.netPay = source["netPay"];
	        this.employerCharges = source["employerCharges"];
	    }
	}
	export class PeriodTrend {
	    period: string;
	    status: string;
	    headcount: number;
	    gross: number;
	    net: number;
	    incomeTax: number;
	    employeeSocial: number;
	    employerCharges: number;
	    employerCost: number;
	    overtime: number;
	    advances: number;
	    errors: number;
	
	    static createFrom(source: any = {}) {
	        return new PeriodTrend(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.status = source["status"];
	        this.headcount = source["headcount"];
	        this.gross = source["gross"];
	        this.net = source["net"];
	        this.incomeTax = source["incomeTax"];
	        this.employeeSocial = source["employeeSocial"];
	        this.employerCharges = source["employerCharges"];
	        this.employerCost = source["employerCost"];
	        this.overtime = source["overtime"];
	        this.advances = source["advances"];
	        this.errors = source["errors"];
	    }
	}
	export class Dashboard {
	    generatedAt: string;
	    headcount: number;
	    averageGross: number;
	    medianGross: number;
	    trend: PeriodTrend[];
	    bySite: Bucket[];
	    byDepartment: Bucket[];
	    byContract: Bucket[];
	    byGender: Bucket[];
	    byAge: Bucket[];
	    bySeniority: Bucket[];
	    bySalaryBand: Bucket[];
	    missingCnss: number;
	    missingBirthDate: number;
	    missingHireDate: number;
	    leaveDaysYear: number;
	
	    static createFrom(source: any = {}) {
	        return new Dashboard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.generatedAt = source["generatedAt"];
	        this.headcount = source["headcount"];
	        this.averageGross = source["averageGross"];
	        this.medianGross = source["medianGross"];
	        this.trend = this.convertValues(source["trend"], PeriodTrend);
	        this.bySite = this.convertValues(source["bySite"], Bucket);
	        this.byDepartment = this.convertValues(source["byDepartment"], Bucket);
	        this.byContract = this.convertValues(source["byContract"], Bucket);
	        this.byGender = this.convertValues(source["byGender"], Bucket);
	        this.byAge = this.convertValues(source["byAge"], Bucket);
	        this.bySeniority = this.convertValues(source["bySeniority"], Bucket);
	        this.bySalaryBand = this.convertValues(source["bySalaryBand"], Bucket);
	        this.missingCnss = source["missingCnss"];
	        this.missingBirthDate = source["missingBirthDate"];
	        this.missingHireDate = source["missingHireDate"];
	        this.leaveDaysYear = source["leaveDaysYear"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DataNoticeField {
	    field: string;
	    label: string;
	    message: string;
	    severity: string;
	
	    static createFrom(source: any = {}) {
	        return new DataNoticeField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.field = source["field"];
	        this.label = source["label"];
	        this.message = source["message"];
	        this.severity = source["severity"];
	    }
	}
	export class DataNotice {
	    id: string;
	    scope: string;
	    entityId: string;
	    siteId: string;
	    label: string;
	    severity: string;
	    fields: DataNoticeField[];
	
	    static createFrom(source: any = {}) {
	        return new DataNotice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.scope = source["scope"];
	        this.entityId = source["entityId"];
	        this.siteId = source["siteId"];
	        this.label = source["label"];
	        this.severity = source["severity"];
	        this.fields = this.convertValues(source["fields"], DataNoticeField);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class DataNoticeSite {
	    siteId: string;
	    name: string;
	    blocking: number;
	    todo: number;
	
	    static createFrom(source: any = {}) {
	        return new DataNoticeSite(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.siteId = source["siteId"];
	        this.name = source["name"];
	        this.blocking = source["blocking"];
	        this.todo = source["todo"];
	    }
	}
	export class DataNotices {
	    blocking: number;
	    todo: number;
	    sites: DataNoticeSite[];
	    general: DataNotice[];
	    employees: DataNotice[];
	    nextCursor: string;
	    employeeMatches: number;
	
	    static createFrom(source: any = {}) {
	        return new DataNotices(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.blocking = source["blocking"];
	        this.todo = source["todo"];
	        this.sites = this.convertValues(source["sites"], DataNoticeSite);
	        this.general = this.convertValues(source["general"], DataNotice);
	        this.employees = this.convertValues(source["employees"], DataNotice);
	        this.nextCursor = source["nextCursor"];
	        this.employeeMatches = source["employeeMatches"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DemoSeedResult {
	    employees: number;
	    periods: string[];
	    sites: number;
	    leaves: number;
	
	    static createFrom(source: any = {}) {
	        return new DemoSeedResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employees = source["employees"];
	        this.periods = source["periods"];
	        this.sites = source["sites"];
	        this.leaves = source["leaves"];
	    }
	}
	export class DirectoryUser {
	    username: string;
	    displayName: string;
	    role: string;
	    enabled: boolean;
	    paused: boolean;
	    allowedModules: string[];
	    siteIds: string[];
	    managedByMain: boolean;
	    mustChangePassword: boolean;
	    lastLoginAt: string;
	    language?: string;
	    groupAccount?: string;
	
	    static createFrom(source: any = {}) {
	        return new DirectoryUser(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.username = source["username"];
	        this.displayName = source["displayName"];
	        this.role = source["role"];
	        this.enabled = source["enabled"];
	        this.paused = source["paused"];
	        this.allowedModules = source["allowedModules"];
	        this.siteIds = source["siteIds"];
	        this.managedByMain = source["managedByMain"];
	        this.mustChangePassword = source["mustChangePassword"];
	        this.lastLoginAt = source["lastLoginAt"];
	        this.language = source["language"];
	        this.groupAccount = source["groupAccount"];
	    }
	}
	export class EmployeeDocument {
	    id: string;
	    employeeId: string;
	    fileName: string;
	    mime: string;
	    size: number;
	    sha256: string;
	    label?: string;
	    uploadedAt: string;
	    uploadedBy?: string;
	    updatedAt?: string;
	    deleted?: boolean;
	    content?: string;
	
	    static createFrom(source: any = {}) {
	        return new EmployeeDocument(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.employeeId = source["employeeId"];
	        this.fileName = source["fileName"];
	        this.mime = source["mime"];
	        this.size = source["size"];
	        this.sha256 = source["sha256"];
	        this.label = source["label"];
	        this.uploadedAt = source["uploadedAt"];
	        this.uploadedBy = source["uploadedBy"];
	        this.updatedAt = source["updatedAt"];
	        this.deleted = source["deleted"];
	        this.content = source["content"];
	    }
	}
	export class NavetteRow {
	    employeeId: string;
	    employeeName: string;
	    siteId: string;
	    restDay: string;
	    dailyPaid?: boolean;
	    days: Record<number, string>;
	    present: number;
	    rcp: number;
	    cge: number;
	    jf: number;
	    repos: number;
	    cgs: number;
	    mal: number;
	    abs: number;
	    mat: number;
	    cn: number;
	    paidDays: number;
	    paidHalves: number;
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new NavetteRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.employeeName = source["employeeName"];
	        this.siteId = source["siteId"];
	        this.restDay = source["restDay"];
	        this.dailyPaid = source["dailyPaid"];
	        this.days = source["days"];
	        this.present = source["present"];
	        this.rcp = source["rcp"];
	        this.cge = source["cge"];
	        this.jf = source["jf"];
	        this.repos = source["repos"];
	        this.cgs = source["cgs"];
	        this.mal = source["mal"];
	        this.abs = source["abs"];
	        this.mat = source["mat"];
	        this.cn = source["cn"];
	        this.paidDays = source["paidDays"];
	        this.paidHalves = source["paidHalves"];
	        this.total = source["total"];
	    }
	}
	export class EmployeeNavette {
	    row: NavetteRow;
	    periodStatus: string;
	    payrollRead: boolean;
	    inPeriod: boolean;
	    payrollHalves: number;
	    hourlyPaid: boolean;
	    hoursHundredths: number;
	    hoursTyped: boolean;
	
	    static createFrom(source: any = {}) {
	        return new EmployeeNavette(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.row = this.convertValues(source["row"], NavetteRow);
	        this.periodStatus = source["periodStatus"];
	        this.payrollRead = source["payrollRead"];
	        this.inPeriod = source["inPeriod"];
	        this.payrollHalves = source["payrollHalves"];
	        this.hourlyPaid = source["hourlyPaid"];
	        this.hoursHundredths = source["hoursHundredths"];
	        this.hoursTyped = source["hoursTyped"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ImportStats {
	    imported: number;
	    rejected: number;
	    errors: string[];
	    warnings: string[];
	    durationMs: number;
	
	    static createFrom(source: any = {}) {
	        return new ImportStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.imported = source["imported"];
	        this.rejected = source["rejected"];
	        this.errors = source["errors"];
	        this.warnings = source["warnings"];
	        this.durationMs = source["durationMs"];
	    }
	}
	export class JoinClearResult {
	    droppedOutbox: number;
	    pausedUsers: string[];
	    revokedKeys: string[];
	
	    static createFrom(source: any = {}) {
	        return new JoinClearResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.droppedOutbox = source["droppedOutbox"];
	        this.pausedUsers = source["pausedUsers"];
	        this.revokedKeys = source["revokedKeys"];
	    }
	}
	export class JoinCollision {
	    kind: string;
	    id: string;
	    name: string;
	    field: string;
	    with: string;
	
	    static createFrom(source: any = {}) {
	        return new JoinCollision(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.field = source["field"];
	        this.with = source["with"];
	    }
	}
	export class JoinSiteRemap {
	    from: string;
	    to: string;
	    name: string;
	    existing: boolean;
	
	    static createFrom(source: any = {}) {
	        return new JoinSiteRemap(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.name = source["name"];
	        this.existing = source["existing"];
	    }
	}
	export class JoinMergeReport {
	    sites: JoinSiteRemap[];
	    counts: Record<string, number>;
	    collisions: JoinCollision[];
	    skipped: Record<string, number>;
	    employees: string[];
	    talents: string[];
	    periods: string[];
	    monthsKept: string[];
	
	    static createFrom(source: any = {}) {
	        return new JoinMergeReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sites = this.convertValues(source["sites"], JoinSiteRemap);
	        this.counts = source["counts"];
	        this.collisions = this.convertValues(source["collisions"], JoinCollision);
	        this.skipped = source["skipped"];
	        this.employees = source["employees"];
	        this.talents = source["talents"];
	        this.periods = source["periods"];
	        this.monthsKept = source["monthsKept"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class JoinSiteCount {
	    id: string;
	    name: string;
	    employees: number;
	
	    static createFrom(source: any = {}) {
	        return new JoinSiteCount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.employees = source["employees"];
	    }
	}
	
	export class LeaveBalance {
	    employeeId: string;
	    hireDate: string;
	    seniorityYears: number;
	    annualEntitlement: number;
	    accruedDays: number;
	    takenPaidDays: number;
	    remainingDays: number;
	
	    static createFrom(source: any = {}) {
	        return new LeaveBalance(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.employeeId = source["employeeId"];
	        this.hireDate = source["hireDate"];
	        this.seniorityYears = source["seniorityYears"];
	        this.annualEntitlement = source["annualEntitlement"];
	        this.accruedDays = source["accruedDays"];
	        this.takenPaidDays = source["takenPaidDays"];
	        this.remainingDays = source["remainingDays"];
	    }
	}
	export class LeaveInput {
	    id: number;
	    employeeId: string;
	    leaveType: string;
	    startDate: string;
	    endDate: string;
	    days: number;
	    status: string;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new LeaveInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.employeeId = source["employeeId"];
	        this.leaveType = source["leaveType"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.days = source["days"];
	        this.status = source["status"];
	        this.note = source["note"];
	    }
	}
	export class LeaveRecord {
	    id: number;
	    employeeId: string;
	    employeeName: string;
	    leaveType: string;
	    startDate: string;
	    endDate: string;
	    days: number;
	    status: string;
	    note: string;
	    createdAt: string;
	
	    static createFrom(source: any = {}) {
	        return new LeaveRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.employeeId = source["employeeId"];
	        this.employeeName = source["employeeName"];
	        this.leaveType = source["leaveType"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.days = source["days"];
	        this.status = source["status"];
	        this.note = source["note"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class MCPAuditEntry {
	    id: number;
	    keyId: number;
	    keyName: string;
	    tool: string;
	    ok: boolean;
	    detail: string;
	    durationMs: number;
	    createdAt: string;
	
	    static createFrom(source: any = {}) {
	        return new MCPAuditEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.keyId = source["keyId"];
	        this.keyName = source["keyName"];
	        this.tool = source["tool"];
	        this.ok = source["ok"];
	        this.detail = source["detail"];
	        this.durationMs = source["durationMs"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class MCPKey {
	    id: number;
	    name: string;
	    prefix: string;
	    scopes: string[];
	    siteIds: string[];
	    createdBy: number;
	    createdAt: string;
	    expiresAt: string;
	    lastUsedAt: string;
	    revokedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new MCPKey(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.prefix = source["prefix"];
	        this.scopes = source["scopes"];
	        this.siteIds = source["siteIds"];
	        this.createdBy = source["createdBy"];
	        this.createdAt = source["createdAt"];
	        this.expiresAt = source["expiresAt"];
	        this.lastUsedAt = source["lastUsedAt"];
	        this.revokedAt = source["revokedAt"];
	    }
	}
	export class MCPKeyInput {
	    name: string;
	    scopes: string[];
	    siteIds: string[];
	    expiresInDays: number;
	
	    static createFrom(source: any = {}) {
	        return new MCPKeyInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.scopes = source["scopes"];
	        this.siteIds = source["siteIds"];
	        this.expiresInDays = source["expiresInDays"];
	    }
	}
	export class MatriculePreview {
	    value: string;
	    mode: string;
	    editable: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MatriculePreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.value = source["value"];
	        this.mode = source["mode"];
	        this.editable = source["editable"];
	    }
	}
	export class MatriculeScheme {
	    mode: string;
	    prefix: string;
	    separator: string;
	    siteSegment: boolean;
	    siteCodes: Record<string, string>;
	    installationCode: string;
	    yearSegment: boolean;
	    width: number;
	    start: number;
	    allowEdit: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MatriculeScheme(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.prefix = source["prefix"];
	        this.separator = source["separator"];
	        this.siteSegment = source["siteSegment"];
	        this.siteCodes = source["siteCodes"];
	        this.installationCode = source["installationCode"];
	        this.yearSegment = source["yearSegment"];
	        this.width = source["width"];
	        this.start = source["start"];
	        this.allowEdit = source["allowEdit"];
	    }
	}
	export class NavetteEntry {
	    siteId: string;
	    month: string;
	    employeeId: string;
	    day: number;
	    code: string;
	
	    static createFrom(source: any = {}) {
	        return new NavetteEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.siteId = source["siteId"];
	        this.month = source["month"];
	        this.employeeId = source["employeeId"];
	        this.day = source["day"];
	        this.code = source["code"];
	    }
	}
	export class NavetteImportResult {
	    rows: number;
	    cells: number;
	    unmatched: string[];
	
	    static createFrom(source: any = {}) {
	        return new NavetteImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rows = source["rows"];
	        this.cells = source["cells"];
	        this.unmatched = source["unmatched"];
	    }
	}
	
	export class Page {
	    items: payroll.Employee[];
	    nextCursor: string;
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new Page(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], payroll.Employee);
	        this.nextCursor = source["nextCursor"];
	        this.total = source["total"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Period {
	    period: string;
	    status: string;
	    copiedFrom: string;
	    employeeCount: number;
	    grossCentimes: number;
	    createdAt: string;
	    closedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Period(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.period = source["period"];
	        this.status = source["status"];
	        this.copiedFrom = source["copiedFrom"];
	        this.employeeCount = source["employeeCount"];
	        this.grossCentimes = source["grossCentimes"];
	        this.createdAt = source["createdAt"];
	        this.closedAt = source["closedAt"];
	    }
	}
	
	export class RelayDevice {
	    deviceId: string;
	    kid: string;
	    role: string;
	    sites: string;
	    kind: string;
	    label: string;
	    os: string;
	    status: string;
	    at: number;
	    by: string;
	
	    static createFrom(source: any = {}) {
	        return new RelayDevice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.deviceId = source["deviceId"];
	        this.kid = source["kid"];
	        this.role = source["role"];
	        this.sites = source["sites"];
	        this.kind = source["kind"];
	        this.label = source["label"];
	        this.os = source["os"];
	        this.status = source["status"];
	        this.at = source["at"];
	        this.by = source["by"];
	    }
	}
	export class RememberedSession {
	    id: number;
	    userId: number;
	    userDisplayName: string;
	    username: string;
	    deviceName: string;
	    createdAt: string;
	    lastUsedAt: string;
	    expiresAt: string;
	
	    static createFrom(source: any = {}) {
	        return new RememberedSession(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.userId = source["userId"];
	        this.userDisplayName = source["userDisplayName"];
	        this.username = source["username"];
	        this.deviceName = source["deviceName"];
	        this.createdAt = source["createdAt"];
	        this.lastUsedAt = source["lastUsedAt"];
	        this.expiresAt = source["expiresAt"];
	    }
	}
	export class RenumberChange {
	    oldId: string;
	    newId: string;
	    firstName: string;
	    lastName: string;
	    hireDate: string;
	    exited: boolean;
	    siteId: string;
	
	    static createFrom(source: any = {}) {
	        return new RenumberChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.oldId = source["oldId"];
	        this.newId = source["newId"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.hireDate = source["hireDate"];
	        this.exited = source["exited"];
	        this.siteId = source["siteId"];
	    }
	}
	export class RenumberGroup {
	    siteId: string;
	    sites: string[];
	    prefix: string;
	    size: number;
	    changes: RenumberChange[];
	
	    static createFrom(source: any = {}) {
	        return new RenumberGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.siteId = source["siteId"];
	        this.sites = source["sites"];
	        this.prefix = source["prefix"];
	        this.size = source["size"];
	        this.changes = this.convertValues(source["changes"], RenumberChange);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RenumberSkip {
	    id: string;
	    firstName: string;
	    lastName: string;
	    siteId: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new RenumberSkip(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.siteId = source["siteId"];
	        this.reason = source["reason"];
	    }
	}
	export class SearchHit {
	    id: string;
	    firstName: string;
	    lastName: string;
	    jobTitle: string;
	    siteId: string;
	
	    static createFrom(source: any = {}) {
	        return new SearchHit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.jobTitle = source["jobTitle"];
	        this.siteId = source["siteId"];
	    }
	}
	export class SearchPage {
	    items: SearchHit[];
	    nextCursor: string;
	
	    static createFrom(source: any = {}) {
	        return new SearchPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], SearchHit);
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
	export class SetupSiteFacts {
	    id: string;
	    name: string;
	    color: string;
	    isLocal: boolean;
	    hasCnssAffiliate: boolean;
	    hasRib: boolean;
	    hasSyncEndpoint: boolean;
	    hasSyncToken: boolean;
	    employees: number;
	
	    static createFrom(source: any = {}) {
	        return new SetupSiteFacts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.color = source["color"];
	        this.isLocal = source["isLocal"];
	        this.hasCnssAffiliate = source["hasCnssAffiliate"];
	        this.hasRib = source["hasRib"];
	        this.hasSyncEndpoint = source["hasSyncEndpoint"];
	        this.hasSyncToken = source["hasSyncToken"];
	        this.employees = source["employees"];
	    }
	}
	export class SetupFacts {
	    companyMissing: string[];
	    hasLogo: boolean;
	    sageMapped: boolean;
	    sites: SetupSiteFacts[];
	    nonAdminUsers: number;
	    employees: number;
	    periods: number;
	    devices: number;
	    relayConfigured: boolean;
	    relayDailyBackup: boolean;
	    relayLastBackupAt: string;
	
	    static createFrom(source: any = {}) {
	        return new SetupFacts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.companyMissing = source["companyMissing"];
	        this.hasLogo = source["hasLogo"];
	        this.sageMapped = source["sageMapped"];
	        this.sites = this.convertValues(source["sites"], SetupSiteFacts);
	        this.nonAdminUsers = source["nonAdminUsers"];
	        this.employees = source["employees"];
	        this.periods = source["periods"];
	        this.devices = source["devices"];
	        this.relayConfigured = source["relayConfigured"];
	        this.relayDailyBackup = source["relayDailyBackup"];
	        this.relayLastBackupAt = source["relayLastBackupAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SetupChecklist {
	    confirmed: string[];
	    dismissed: boolean;
	    facts: SetupFacts;
	
	    static createFrom(source: any = {}) {
	        return new SetupChecklist(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.confirmed = source["confirmed"];
	        this.dismissed = source["dismissed"];
	        this.facts = this.convertValues(source["facts"], SetupFacts);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class Site {
	    id: string;
	    name: string;
	    address: string;
	    cnssAffiliate: string;
	    rib: string;
	    isLocal: boolean;
	    syncEndpoint: string;
	    syncToken?: string;
	    useWireGuard: boolean;
	    enabled: boolean;
	    lastSyncAt: string;
	    lastSyncStatus: string;
	    color: string;
	    tokenCheckedAt: string;
	    tokenCheckStatus: string;
	    hasSyncToken: boolean;
	    logo: string;
	
	    static createFrom(source: any = {}) {
	        return new Site(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.address = source["address"];
	        this.cnssAffiliate = source["cnssAffiliate"];
	        this.rib = source["rib"];
	        this.isLocal = source["isLocal"];
	        this.syncEndpoint = source["syncEndpoint"];
	        this.syncToken = source["syncToken"];
	        this.useWireGuard = source["useWireGuard"];
	        this.enabled = source["enabled"];
	        this.lastSyncAt = source["lastSyncAt"];
	        this.lastSyncStatus = source["lastSyncStatus"];
	        this.color = source["color"];
	        this.tokenCheckedAt = source["tokenCheckedAt"];
	        this.tokenCheckStatus = source["tokenCheckStatus"];
	        this.hasSyncToken = source["hasSyncToken"];
	        this.logo = source["logo"];
	    }
	}
	export class SiteIdentity {
	    legalName: string;
	    address: string;
	    city: string;
	    ice: string;
	    if: string;
	    rc: string;
	    patente: string;
	    affiliateCnss: string;
	    letterhead?: hrdocs.Letterhead;
	
	    static createFrom(source: any = {}) {
	        return new SiteIdentity(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.legalName = source["legalName"];
	        this.address = source["address"];
	        this.city = source["city"];
	        this.ice = source["ice"];
	        this.if = source["if"];
	        this.rc = source["rc"];
	        this.patente = source["patente"];
	        this.affiliateCnss = source["affiliateCnss"];
	        this.letterhead = this.convertValues(source["letterhead"], hrdocs.Letterhead);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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
	    name: string;
	    kind: string;
	    reason: string;
	    createdAt: string;
	    size: number;
	    sha256: string;
	    employees: number;
	    periods: number;
	    lastMonth: string;
	    problem?: string;
	
	    static createFrom(source: any = {}) {
	        return new Snapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.reason = source["reason"];
	        this.createdAt = source["createdAt"];
	        this.size = source["size"];
	        this.sha256 = source["sha256"];
	        this.employees = source["employees"];
	        this.periods = source["periods"];
	        this.lastMonth = source["lastMonth"];
	        this.problem = source["problem"];
	    }
	}
	export class SyncSnapshot {
	    originSiteId: string;
	    generatedAt: string;
	    sites: Site[];
	    employees: payroll.Employee[];
	    navette: NavetteEntry[];
	
	    static createFrom(source: any = {}) {
	        return new SyncSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.originSiteId = source["originSiteId"];
	        this.generatedAt = source["generatedAt"];
	        this.sites = this.convertValues(source["sites"], Site);
	        this.employees = this.convertValues(source["employees"], payroll.Employee);
	        this.navette = this.convertValues(source["navette"], NavetteEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TalentPage {
	    items: talents.Talent[];
	    nextCursor: string;
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new TalentPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], talents.Talent);
	        this.nextCursor = source["nextCursor"];
	        this.total = source["total"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TemplateVersion {
	    savedAt: string;
	    author: string;
	    title: string;
	    body: string;
	    format: string;
	    page: hrdocs.PageSetup;
	
	    static createFrom(source: any = {}) {
	        return new TemplateVersion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.savedAt = source["savedAt"];
	        this.author = source["author"];
	        this.title = source["title"];
	        this.body = source["body"];
	        this.format = source["format"];
	        this.page = this.convertValues(source["page"], hrdocs.PageSetup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UserAdminAuditEntry {
	    commandId: string;
	    origin: string;
	    targetKid: string;
	    targetLabel: string;
	    authorLabel: string;
	    op: string;
	    username: string;
	    status: string;
	    detail: string;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new UserAdminAuditEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.commandId = source["commandId"];
	        this.origin = source["origin"];
	        this.targetKid = source["targetKid"];
	        this.targetLabel = source["targetLabel"];
	        this.authorLabel = source["authorLabel"];
	        this.op = source["op"];
	        this.username = source["username"];
	        this.status = source["status"];
	        this.detail = source["detail"];
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	}

}

export namespace talents {
	
	export class OnboardingStep {
	    key: string;
	    label: string;
	    done: boolean;
	    doneAt?: string;
	    doneBy?: string;
	    notes?: string;
	
	    static createFrom(source: any = {}) {
	        return new OnboardingStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.key = source["key"];
	        this.label = source["label"];
	        this.done = source["done"];
	        this.doneAt = source["doneAt"];
	        this.doneBy = source["doneBy"];
	        this.notes = source["notes"];
	    }
	}
	export class Onboarding {
	    talentId: string;
	    steps: OnboardingStep[];
	    notes?: string;
	    updatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new Onboarding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.talentId = source["talentId"];
	        this.steps = this.convertValues(source["steps"], OnboardingStep);
	        this.notes = source["notes"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class StageEndingSoon {
	    talentId: string;
	    firstName: string;
	    lastName: string;
	    siteId?: string;
	    endDate: string;
	    daysLeft: number;
	
	    static createFrom(source: any = {}) {
	        return new StageEndingSoon(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.talentId = source["talentId"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.siteId = source["siteId"];
	        this.endDate = source["endDate"];
	        this.daysLeft = source["daysLeft"];
	    }
	}
	export class Report {
	    generatedAt: string;
	    withinDays: number;
	    total: number;
	    byKind: Record<string, number>;
	    byStatus: Record<string, number>;
	    bySite: Record<string, number>;
	    activeStagiaires: number;
	    converted: number;
	    stagesEndingSoon: StageEndingSoon[];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.generatedAt = source["generatedAt"];
	        this.withinDays = source["withinDays"];
	        this.total = source["total"];
	        this.byKind = source["byKind"];
	        this.byStatus = source["byStatus"];
	        this.bySite = source["bySite"];
	        this.activeStagiaires = source["activeStagiaires"];
	        this.converted = source["converted"];
	        this.stagesEndingSoon = this.convertValues(source["stagesEndingSoon"], StageEndingSoon);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StageConvention {
	    regime: string;
	    startDate?: string;
	    endDate?: string;
	    etablissement?: string;
	    diploma?: string;
	    anapecNumber?: string;
	    tuteurName?: string;
	    tuteurEmail?: string;
	    indemniteMonthlyCentimes?: number;
	    conventionRef?: string;
	
	    static createFrom(source: any = {}) {
	        return new StageConvention(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.regime = source["regime"];
	        this.startDate = source["startDate"];
	        this.endDate = source["endDate"];
	        this.etablissement = source["etablissement"];
	        this.diploma = source["diploma"];
	        this.anapecNumber = source["anapecNumber"];
	        this.tuteurName = source["tuteurName"];
	        this.tuteurEmail = source["tuteurEmail"];
	        this.indemniteMonthlyCentimes = source["indemniteMonthlyCentimes"];
	        this.conventionRef = source["conventionRef"];
	    }
	}
	
	export class Talent {
	    id: string;
	    kind: string;
	    status: string;
	    firstName: string;
	    lastName: string;
	    cin?: string;
	    cnss?: string;
	    nationality?: string;
	    idDocType?: string;
	    idDocNumber?: string;
	    idDocExpiry?: string;
	    birthDate?: string;
	    gender?: string;
	    email?: string;
	    phone?: string;
	    address?: string;
	    city?: string;
	    siteId?: string;
	    jobTitle?: string;
	    department?: string;
	    stage?: StageConvention;
	    skills?: string[];
	    source?: string;
	    notes?: string;
	    convertedEmployeeId?: string;
	    personUid?: string;
	    updatedAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new Talent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.status = source["status"];
	        this.firstName = source["firstName"];
	        this.lastName = source["lastName"];
	        this.cin = source["cin"];
	        this.cnss = source["cnss"];
	        this.nationality = source["nationality"];
	        this.idDocType = source["idDocType"];
	        this.idDocNumber = source["idDocNumber"];
	        this.idDocExpiry = source["idDocExpiry"];
	        this.birthDate = source["birthDate"];
	        this.gender = source["gender"];
	        this.email = source["email"];
	        this.phone = source["phone"];
	        this.address = source["address"];
	        this.city = source["city"];
	        this.siteId = source["siteId"];
	        this.jobTitle = source["jobTitle"];
	        this.department = source["department"];
	        this.stage = this.convertValues(source["stage"], StageConvention);
	        this.skills = source["skills"];
	        this.source = source["source"];
	        this.notes = source["notes"];
	        this.convertedEmployeeId = source["convertedEmployeeId"];
	        this.personUid = source["personUid"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UpgradeInput {
	    Matricule: string;
	    HireDate: string;
	    ContractType: string;
	    GrossCentimes: number;
	    BaseSalaryCentimes: number;
	    Period: string;
	
	    static createFrom(source: any = {}) {
	        return new UpgradeInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Matricule = source["Matricule"];
	        this.HireDate = source["HireDate"];
	        this.ContractType = source["ContractType"];
	        this.GrossCentimes = source["GrossCentimes"];
	        this.BaseSalaryCentimes = source["BaseSalaryCentimes"];
	        this.Period = source["Period"];
	    }
	}

}

export namespace telemetry {
	
	export class App {
	    version: string;
	    os: string;
	    arch: string;
	    build: string;
	    installType: string;
	
	    static createFrom(source: any = {}) {
	        return new App(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.os = source["os"];
	        this.arch = source["arch"];
	        this.build = source["build"];
	        this.installType = source["installType"];
	    }
	}
	export class Report {
	    schema: number;
	    installId: string;
	    app: App;
	    kind: string;
	    manual: boolean;
	    occurredAt: string;
	    component: string;
	    errorType: string;
	    message: string;
	    stack: string;
	    frames: string[];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.schema = source["schema"];
	        this.installId = source["installId"];
	        this.app = this.convertValues(source["app"], App);
	        this.kind = source["kind"];
	        this.manual = source["manual"];
	        this.occurredAt = source["occurredAt"];
	        this.component = source["component"];
	        this.errorType = source["errorType"];
	        this.message = source["message"];
	        this.stack = source["stack"];
	        this.frames = source["frames"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LocalCrash {
	    id: string;
	    report: Report;
	    detail?: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalCrash(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.report = this.convertValues(source["report"], Report);
	        this.detail = source["detail"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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

export namespace updater {
	
	export class JournalEntry {
	    // Go type: time
	    at: any;
	    level: string;
	    event: string;
	    version?: string;
	    message: string;
	    count?: number;
	
	    static createFrom(source: any = {}) {
	        return new JournalEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = this.convertValues(source["at"], null);
	        this.level = source["level"];
	        this.event = source["event"];
	        this.version = source["version"];
	        this.message = source["message"];
	        this.count = source["count"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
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
	    enabled: boolean;
	    currentVersion: string;
	    mode: string;
	    reason?: string;
	    store?: boolean;
	    state: string;
	    availableVersion?: string;
	    notes?: string;
	    releaseDate?: string;
	    downloadPage?: string;
	    lastCheck?: string;
	    error?: string;
	    errorCode?: string;
	    rolledBackFrom?: string;
	    rolledBackTo?: string;
	    rollbackReason?: string;
	    rollbackCode?: string;
	    backupPath?: string;
	    downloaded?: number;
	    total?: number;
	    progress: number;
	    applyError?: string;
	    silentUpdates: boolean;
	    silentUpdatesPolicy?: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.currentVersion = source["currentVersion"];
	        this.mode = source["mode"];
	        this.reason = source["reason"];
	        this.store = source["store"];
	        this.state = source["state"];
	        this.availableVersion = source["availableVersion"];
	        this.notes = source["notes"];
	        this.releaseDate = source["releaseDate"];
	        this.downloadPage = source["downloadPage"];
	        this.lastCheck = source["lastCheck"];
	        this.error = source["error"];
	        this.errorCode = source["errorCode"];
	        this.rolledBackFrom = source["rolledBackFrom"];
	        this.rolledBackTo = source["rolledBackTo"];
	        this.rollbackReason = source["rollbackReason"];
	        this.rollbackCode = source["rollbackCode"];
	        this.backupPath = source["backupPath"];
	        this.downloaded = source["downloaded"];
	        this.total = source["total"];
	        this.progress = source["progress"];
	        this.applyError = source["applyError"];
	        this.silentUpdates = source["silentUpdates"];
	        this.silentUpdatesPolicy = source["silentUpdatesPolicy"];
	    }
	}

}

