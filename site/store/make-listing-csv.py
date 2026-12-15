#!/usr/bin/env python3
"""Microsoft Store listing import folder for Radex Paie & RH (fr-fr, en-us, ar-ma).

Usage:  python3 -I site/store/make-listing-csv.py [--out <parent dir>]
        -> <parent dir>/radex-paie-store-import/ (default parent: ~/Desktop/radex-paie-store)

In Partner Center: Store listings > Import listings > choose that FOLDER (Edge
or Chrome). It holds listing-radex-paie.csv and the images.

listing-template.csv is Partner Center's own export (Field / ID / Type rows;
the same for every app of the account). Rules applied (Microsoft docs):
UTF-8; Field/ID/Type unchanged; one column per language-locale code; image
paths relative and starting with the imported folder's name, forward slashes;
"What's new" left empty for a first submission.

FR and EN texts come from listing.md (sections 1 and 2); AR is below.
"""
import csv
import re
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
LANGS = ["fr-fr", "en-us", "ar-ma"]


def section(md: str, start: str, end: str) -> list[str]:
    a = md.index(start)
    b = md.index(end, a)
    return md[a:b].split("\n")


def quote_after(lines: list[str], marker: str) -> str:
    i = next(n for n, line in enumerate(lines) if line.startswith(marker))
    j = i + 1
    while not lines[j].startswith(">"):
        j += 1
    out = []
    while j < len(lines) and lines[j].startswith(">"):
        out.append(lines[j][1:].lstrip())
        j += 1
    return "\n".join(out).strip()


def numbered(lines: list[str], marker: str) -> list[str]:
    i = next(n for n, line in enumerate(lines) if line.startswith(marker)) + 1
    items = []
    for line in lines[i:]:
        m = re.match(r"\d+\. (.*)", line)
        if m:
            items.append(m.group(1).strip())
        elif items and line.startswith("**"):
            break
    return items


def keywords(lines: list[str], marker: str) -> list[str]:
    i = next(n for n, line in enumerate(lines) if line.startswith(marker))
    for line in lines[i:]:
        found = re.findall(r"`([^`]+)`", line)
        if len(found) > 2:
            return found
    return []


md = (HERE / "listing.md").read_text(encoding="utf-8")
fr = section(md, "## 1. Store listing", "## 2. Store listing")
en = section(md, "## 2. Store listing", "## 3. Properties")

CAPTIONS = {
    "fr-fr": ["Tableau de bord RH et paie", "Préparation de la paie mensuelle", "Bulletin de paie détaillé",
              "Déclaration CNSS e-BDS contrôlée", "Virements bancaires et exports comptables",
              "Navette et pointage ZKTeco", "Documents RH et éditeur de modèles", "Multi-sites et synchronisation chiffrée"],
    "en-us": ["HR & payroll dashboard", "Monthly payroll preparation", "Detailed payslip", "Validated CNSS e-BDS filing",
              "Bank transfers & accounting exports", "Attendance sheet & ZKTeco time clocks",
              "HR documents & template editor", "Multi-site encrypted sync"],
    "ar-ma": ["لوحة قيادة الموارد البشرية والأجور", "إعداد الأجور الشهرية", "ورقة أداء مفصلة",
              "تصريح الضمان الاجتماعي e-BDS مُراقَب", "التحويلات البنكية والتصديرات المحاسبية",
              "ورقة الحضور وأجهزة ZKTeco", "وثائق الموارد البشرية ومحرر النماذج", "تعدد المواقع ومزامنة مشفّرة"],
}

RELEASE = {
    "fr-fr": "Première version sur le Microsoft Store. Interface en français, anglais et arabe ; fiche collaborateur avec tout "
             "l’historique (bulletins, attestations, activités) ; instantanés quotidiens de la base conservés 15 jours ; "
             "notifications des valeurs manquantes ; recherche globale (Ctrl+K) ; matricules automatiques ; listes déroulantes "
             "et onglets redessinés.",
    "en-us": "First release on the Microsoft Store. Interface in French, English and Arabic; employee file with the full history "
             "(payslips, certificates, activity); daily database snapshots kept 15 days; missing-data notifications; global "
             "search (Ctrl+K); automatic employee numbers; redesigned dropdowns and tabs.",
    "ar-ma": "أول إصدار على متجر Microsoft. واجهة بالفرنسية والإنجليزية والعربية؛ ملف الأجير بكامل تاريخه (أوراق الأداء، "
             "الشهادات، الأنشطة)؛ نسخ يومية لقاعدة البيانات تُحفظ 15 يومًا؛ تنبيهات للبيانات الناقصة؛ بحث شامل (Ctrl+K)؛ "
             "أرقام تسجيل تلقائية؛ قوائم منسدلة وألسنة بتصميم جديد.",
}

AR_DESCRIPTION = """Radex Paie & RH برنامج مكتبي لمسؤولي الموارد البشرية والأجور في المغرب، بواجهة بالفرنسية والإنجليزية والعربية. يحسب الأجور ويراقبها، ويُعدّ تصريحات الضمان الاجتماعي (CNSS) وملفات التحويل البنكي، ويحفظ جميع بياناتكم في قاعدة PostgreSQL محلية: بيانات الأجور لا تغادر حواسيبكم بشكل مقروء (المزامنة الاختيارية بين المواقع تنقل نسخًا مشفّرة من طرف إلى طرف فقط).

أجور مطابقة لقواعد 2026
• الضمان الاجتماعي (4,48 % / 8,98 %، سقف 6 000 درهم)، التأمين الإجباري عن المرض AMO (2,26 % / 4,11 %)، التعويضات العائلية، رسم التكوين المهني، CIMR، التعاضدية.
• الضريبة على الدخل حسب الجدول السنوي لسنة 2026، المصاريف المهنية، الخصم عن الأعباء العائلية.
• الأجر الأساسي بالتناسب، الساعات الإضافية 25/50/100 %، منحة الأقدمية، المنح والتعويضات، حساب الصافي إلى الإجمالي.
• مبالغ محسوبة بالسنتيم الكامل؛ إقفال شهري قابل للتراجع؛ استئناف من الشهر السابق.

التصريحات والمخرجات
• تصريح e-BDS للضمان الاجتماعي يُولَّد من الملف المعدّ مسبقًا في Damancom، مع رصد الأُجراء الجدد ومراقبة شاملة.
• تحويلات جماعية بصيغة SIMT 500 و ISO 20022 (pain.001)، وملف CSV آمن.
• قيد الأجور لبرنامج Sage 100 Comptabilité i7، دفتر الأجور، أوراق أداء مع المجاميع السنوية، طباعة و PDF.

الموارد البشرية والحضور
• ورقة الحضور الشهرية، العطل، تقويم الأيام الفاتحة، سجل حضور قابل للتدقيق.
• أجهزة ZKTeco (Standalone، PUSH/ADMS، MB10-VL)، ولوج عن بعد عبر WireGuard مدمج.
• شهادات العمل والأجر، شهادة العمل النهائية، تصفية الحساب، مع محرر نماذج على شاكلة معالج النصوص.

تعدد المواقع والأمان
• مزامنة اختيارية بين المقر والفروع، مشفّرة من طرف إلى طرف: خادم الترحيل لا يستطيع قراءة بياناتكم.
• حسابات محلية، أدوار وصلاحيات حسب الموقع، كلمات مرور Argon2id.
• نسخ احتياطي واسترجاع؛ نسخ يومية تلقائية ونسخة قبل كل إصدار جديد.
• يعمل كليًا دون اتصال. تقارير الأعطال (دون نص حر) وإحصاءات الاستخدام المجهولة اختيارية ومعطّلة افتراضيًا.

Radex Paie & RH أداة مساعدة: اطلبوا من بنككم التحقق من أول ملف تحويل، ومن الضمان الاجتماعي التحقق من أول تصريح."""

AR = {
    "ShortDescription": "برنامج الأجور والموارد البشرية للمقاولات المغربية: حساب الضمان الاجتماعي و AMO والضريبة على الدخل 2026، أوراق الأداء، تصريح e-BDS، تحويلات SIMT 500 و ISO 20022، تصدير Sage 100 i7، أجهزة ZKTeco ووثائق الموارد البشرية. بياناتكم تبقى على حاسوبكم.",
    "Description": AR_DESCRIPTION,
    "Features": [
        "حساب الأجور المغربية 2026: الضمان الاجتماعي، AMO، الضريبة على الدخل، التعويضات العائلية، رسم التكوين، CIMR",
        "أوراق أداء مفصلة مع المجاميع السنوية، طباعة و PDF",
        "تصريح e-BDS للضمان الاجتماعي من الملف المعدّ مسبقًا في Damancom",
        "تحويلات جماعية SIMT 500 و ISO 20022 (pain.001)",
        "تصدير قيد الأجور إلى Sage 100 Comptabilité i7",
        "دفتر الأجور الشهري والبيان السنوي",
        "حساب الصافي إلى الإجمالي ومنحة أقدمية تلقائية",
        "ساعات إضافية 25 / 50 / 100 % وأيام العطل",
        "ورقة الحضور والعطل وسجل حضور قابل للتدقيق",
        "أجهزة ZKTeco: Standalone و PUSH/ADMS و MB10-VL",
        "شهادات العمل وتصفية الحساب",
        "محرر نماذج وثائق الموارد البشرية على شاكلة Word",
        "توقيع وثائق PDF والصور",
        "تعدد المواقع: مزامنة مشفّرة من طرف إلى طرف",
        "حسابات محلية وأدوار وصلاحيات حسب الموقع",
        "قاعدة PostgreSQL محلية: بياناتكم تبقى عندكم",
        "يعمل دون اتصال؛ التشخيص اختياري ومعطّل افتراضيًا",
        "استيراد CSV مُراقَب للأعداد الكبيرة من الأُجراء",
        "واجهة بالفرنسية والإنجليزية والعربية، وضع فاتح وداكن",
        "نسخ احتياطي تلقائي يومي وقبل كل تحديث",
    ],
    "Keywords": ["الأجور المغرب", "برنامج الأجور", "CNSS", "ورقة الأداء", "الموارد البشرية", "Damancom", "Sage 100"],
    "Copyright": "© 2026 Radex. جميع الحقوق محفوظة. Radex Paie & RH علامة تجارية لـ Radex.",
    "Hardware": ["Windows 10 الإصدار 1903 (18362) أو أحدث، x64", "ذاكرة 4 جيجابايت (يُنصح بـ 8)", "WebView2 Runtime (مدمج في Windows 11)"],
}


def three_languages(text: str, lang: str) -> str:
    if lang == "fr-fr":
        return text.replace("logiciel de bureau, en français,", "logiciel de bureau, en français, anglais et arabe,")
    return (text.replace("is a French-language desktop application", "is a desktop application (French, English and Arabic)")
                .replace("The user interface is in French. ", ""))


values: dict[str, dict[str, str]] = {}


def put(field: str, by_lang: dict[str, str]) -> None:
    values[field] = by_lang


put("Title", {lang: "Radex Paie & RH" for lang in LANGS})
put("DevStudio", {lang: "Radex" for lang in LANGS})
put("ShortDescription", {"fr-fr": quote_after(fr, "**Short description**"), "en-us": quote_after(en, "**Short description"),
                         "ar-ma": AR["ShortDescription"]})
put("Description", {"fr-fr": three_languages(quote_after(fr, "**Description**"), "fr-fr"),
                    "en-us": three_languages(quote_after(en, "**Description"), "en-us"), "ar-ma": AR["Description"]})
# Docs: leave "What's new in this version" empty for a first submission.
put("ReleaseNotes", {lang: "" for lang in LANGS})
put("CopyrightTrademarkInformation", {
    "fr-fr": "© 2026 Radex. Tous droits réservés. Radex Paie & RH est une marque de Radex.",
    "en-us": "© 2026 Radex. All rights reserved. Radex Paie & RH is a trademark of Radex.",
    "ar-ma": AR["Copyright"]})
put("AdditionalLicenseTerms", {lang: "https://paie.radex.ma/conditions/" for lang in LANGS})

feat = {"fr-fr": numbered(fr, "**Product features**"), "en-us": numbered(en, "**Product features"), "ar-ma": AR["Features"]}
feat["en-us"][18] = "French, English and Arabic interface; light and dark themes"
feat["fr-fr"][18] = "Interface en français, anglais et arabe ; thème clair et sombre"
for i in range(20):
    put(f"Feature{i + 1}", {lang: feat[lang][i] for lang in LANGS})

kw = {"fr-fr": keywords(fr, "**Search terms"), "en-us": keywords(en, "**Keywords"), "ar-ma": AR["Keywords"]}
for i in range(7):
    put(f"SearchTerm{i + 1}", {lang: kw[lang][i] for lang in LANGS})

hw = {"fr-fr": ["Windows 10 version 1903 (build 18362) ou ultérieure, x64", "4 Go de RAM (8 Go recommandés)",
                "WebView2 Runtime (inclus dans Windows 11)"],
      "en-us": ["Windows 10 version 1903 (build 18362) or later, x64", "4 GB RAM (8 GB recommended)",
                "WebView2 Runtime (built into Windows 11)"],
      "ar-ma": AR["Hardware"]}
for i in range(3):
    put(f"MinimumHardwareReq{i + 1}", {lang: hw[lang][i] for lang in LANGS})

SHOTS = sorted(p.name for p in (HERE / "screenshots").glob("*.png"))
for i, name in enumerate(SHOTS[:10]):
    put(f"DesktopScreenshot{i + 1}", {lang: f"screenshots/{name}" for lang in LANGS})
    put(f"DesktopScreenshotCaption{i + 1}", {lang: CAPTIONS[lang][i] for lang in LANGS})

# Store logos (field names confirmed by a Partner Center import report).
put("StoreLogo300x300", {lang: "logos/app-tile-icon-300x300.png" for lang in LANGS})
put("StoreLogo1080x1080", {lang: "logos/box-art-1080x1080.png" for lang in LANGS})
put("StoreLogo720x1080", {lang: "logos/poster-art-720x1080.png" for lang in LANGS})

LIMITS = {"ShortDescription": 1000, "Description": 10000, "ReleaseNotes": 1500, "Title": 256}
for field, by_lang in values.items():
    limit = LIMITS.get(field, 10000 if field.startswith("Desc") else 200 if field.startswith(("Feature", "Minimum", "DesktopScreenshotCaption")) else 40 if field.startswith("SearchTerm") else 1000)
    for lang, text in by_lang.items():
        if len(text) > limit:
            sys.exit(f"{field} [{lang}] is {len(text)} chars (> {limit})")


def write(path: Path, header: list[str], rows: list[list[str]]) -> None:
    # UTF-8 with BOM so Excel and Partner Center keep the Arabic intact.
    with path.open("w", encoding="utf-8-sig", newline="") as f:
        w = csv.writer(f, quoting=csv.QUOTE_ALL)
        w.writerow(header)
        w.writerows(rows)


IMPORT_DIR_NAME = "radex-paie-store-import"


def build_import_folder(template: Path, dest_parent: Path) -> Path:
    """Folder to pick in Store listings > Import listings: the CSV (Partner
    Center's own Field/ID/Type rows + fr-fr/en-us/ar-ma columns) and the
    images. Image paths start with the folder name, as the docs require."""
    import shutil

    root = dest_parent / IMPORT_DIR_NAME
    if root.exists():
        shutil.rmtree(root)
    (root / "screenshots").mkdir(parents=True)
    (root / "logos").mkdir()
    with template.open(encoding="utf-8-sig", newline="") as f:
        rows = list(csv.reader(f))
    header = rows[0][:4] + LANGS
    out_rows = []
    used: set[str] = set()
    for row in rows[1:]:
        field = row[0].strip()
        cells = row[:4] + [""] * len(LANGS)
        if field in values:
            used.add(field)
            for n, lang in enumerate(LANGS):
                text = values[field].get(lang, "")
                if text.endswith(".png"):
                    shutil.copy2(HERE / text, root / text)
                    text = f"{IMPORT_DIR_NAME}/{text}"
                cells[4 + n] = text
        out_rows.append(cells)
    unknown = sorted(set(values) - used)
    if unknown:
        sys.exit("fields missing from the template: " + ", ".join(unknown))
    write(root / "listing-radex-paie.csv", header, out_rows)
    return root


if __name__ == "__main__":
    # Usage: make-listing-csv.py [--out <parent dir>]   (default: ~/Desktop/radex-paie-store)
    dest = Path(sys.argv[sys.argv.index("--out") + 1]) if "--out" in sys.argv else Path.home() / "Desktop" / "radex-paie-store"
    print(build_import_folder(HERE / "listing-template.csv", dest))
