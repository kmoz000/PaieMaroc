// ax: tiny Accessibility driver for the native smoke (e2e/native/run.sh).
// It talks to ONE process, given by PID (never by name: the installed app has
// the same name), finds elements of its WKWebView by role and visible name,
// clicks them with real mouse events (a real user gesture, which an
// <input type=file> needs) and checks for the sheets AppKit attaches to the
// window (NSOpenPanel, NSSavePanel).
//
//   ax <pid> wait   <role|*> <name> [timeout]   exit 1 if not found in time
//   ax <pid> click  <role|*> <name> [timeout]
//   ax <pid> type   <role|*> <name> <text>      click the field, then type
//   ax <pid> sheet  [timeout]                   prints the sheet's buttons; exit 1 if none
//   ax <pid> nosheet [timeout]                  exit 1 if a sheet is still open
//   ax <pid> cancel                             presses the sheet's Cancel/Annuler
//   ax <pid> dump   [depth]                     debug: role | name per element
//
// Requires Accessibility permission for the terminal running it.
import AppKit
import ApplicationServices

func attr(_ el: AXUIElement, _ name: String) -> AnyObject? {
  var value: AnyObject?
  return AXUIElementCopyAttributeValue(el, name as CFString, &value) == .success ? value : nil
}

func str(_ el: AXUIElement, _ name: String) -> String {
  if let s = attr(el, name) as? String { return s }
  return ""
}

func children(_ el: AXUIElement) -> [AXUIElement] {
  (attr(el, kAXChildrenAttribute) as? [AXUIElement]) ?? []
}

func role(_ el: AXUIElement) -> String { str(el, kAXRoleAttribute) }

func name(_ el: AXUIElement) -> String {
  var parts = [str(el, kAXTitleAttribute), str(el, kAXDescriptionAttribute), str(el, "AXPlaceholderValue"), str(el, kAXHelpAttribute)]
  if let title = attr(el, "AXTitleUIElement") {
    parts.append(str(title as! AXUIElement, kAXValueAttribute))
  }
  if ["AXStaticText", "AXHeading"].contains(role(el)) { parts.append(str(el, kAXValueAttribute)) }
  if role(el) == "AXHeading" || role(el) == "AXButton" || role(el) == "AXRadioButton" || role(el) == "AXLink" {
    // WebKit exposes the visible text of these as static-text descendants
    // (directly, or inside groups for <span>s, e.g. the sidebar buttons).
    _ = walk(el, max: 4) { child, depth in
      if depth > 0 && role(child) == "AXStaticText" { parts.append(str(child, kAXValueAttribute)) }
      return false
    }
  }
  return parts.filter { !$0.isEmpty }.joined(separator: " | ")
}

func walk(_ el: AXUIElement, depth: Int = 0, max: Int = 60, _ visit: (AXUIElement, Int) -> Bool) -> Bool {
  if visit(el, depth) { return true }
  if depth >= max { return false }
  for child in children(el) where walk(child, depth: depth + 1, max: max, visit) { return true }
  return false
}

func windows(_ app: AXUIElement) -> [AXUIElement] { (attr(app, kAXWindowsAttribute) as? [AXUIElement]) ?? [] }

func find(_ app: AXUIElement, _ wantRole: String, _ wantName: String) -> AXUIElement? {
  var found: AXUIElement?
  let needle = wantName.lowercased()
  for window in windows(app) {
    _ = walk(window) { el, _ in
      let r = role(el)
      if wantRole != "*" && r != wantRole { return false }
      if name(el).lowercased().contains(needle) { found = el; return true }
      return false
    }
    if found != nil { break }
  }
  return found
}

func sheet(_ app: AXUIElement) -> AXUIElement? {
  for window in windows(app) {
    for child in children(window) where role(child) == "AXSheet" { return child }
  }
  return nil
}

func dumpTo(_ path: String) {
  var lines: [String] = []
  for window in windows(app) {
    _ = walk(window, max: 40) { el, depth in
      let n = name(el)
      if !n.isEmpty { lines.append(String(repeating: "  ", count: depth) + role(el) + " | " + n) }
      return false
    }
  }
  try? lines.joined(separator: "\n").write(toFile: path, atomically: true, encoding: .utf8)
}

func notFound(_ what: String) -> Never {
  print("ax: not found: \(what)")
  if let path = ProcessInfo.processInfo.environment["AX_DUMP"], !path.isEmpty { dumpTo(path) }
  exit(1)
}

func poll<T>(_ timeout: Double, _ body: () -> T?) -> T? {
  let deadline = Date().addingTimeInterval(timeout)
  repeat {
    if let value = body() { return value }
    usleep(200_000)
  } while Date() < deadline
  return nil
}

func frame(_ el: AXUIElement) -> CGRect? {
  guard let p = attr(el, kAXPositionAttribute), let s = attr(el, kAXSizeAttribute) else { return nil }
  var point = CGPoint.zero, size = CGSize.zero
  AXValueGetValue(p as! AXValue, .cgPoint, &point)
  AXValueGetValue(s as! AXValue, .cgSize, &size)
  return CGRect(origin: point, size: size)
}

func activate(_ pid: pid_t) {
  NSRunningApplication(processIdentifier: pid)?.activate(options: [])
  usleep(300_000)
}

func ownsScreen(_ pid: pid_t, at point: CGPoint? = nil) -> Bool {
  guard NSWorkspace.shared.frontmostApplication?.processIdentifier == pid else { return false }
  guard let point = point else { return true }
  var hit: AXUIElement?
  guard AXUIElementCopyElementAtPosition(AXUIElementCreateSystemWide(), Float(point.x), Float(point.y), &hit) == .success, let element = hit else { return false }
  var owner: pid_t = 0
  return AXUIElementGetPid(element, &owner) == .success && owner == pid
}

func click(_ el: AXUIElement, pid: pid_t) -> Bool {
  // Scroll it into view first (WebKit honours AXScrollToVisible).
  AXUIElementPerformAction(el, "AXScrollToVisible" as CFString)
  usleep(150_000)
  guard let rect = frame(el), rect.width > 0, rect.height > 0 else { return false }
  activate(pid)
  let point = CGPoint(x: rect.midX, y: rect.midY)
  // Never click into another app (the installed one has the same layout):
  // the smoke app must be frontmost and own the element under the point.
  guard ownsScreen(pid, at: point) else {
    print("ax: refusing to click, the point does not belong to PID \(pid)")
    return false
  }
  let source = CGEventSource(stateID: .hidSystemState)
  for type in [CGEventType.leftMouseDown, .leftMouseUp] {
    CGEvent(mouseEventSource: source, mouseType: type, mouseCursorPosition: point, mouseButton: .left)?.post(tap: .cghidEventTap)
    usleep(60_000)
  }
  return true
}

func typeText(_ text: String) {
  let source = CGEventSource(stateID: .hidSystemState)
  for scalar in text.utf16 {
    var unit = scalar
    for down in [true, false] {
      let event = CGEvent(keyboardEventSource: source, virtualKey: 0, keyDown: down)
      event?.keyboardSetUnicodeString(stringLength: 1, unicodeString: &unit)
      event?.post(tap: .cghidEventTap)
    }
    usleep(15_000)
  }
}

let args = CommandLine.arguments
guard args.count >= 3, let pidValue = Int32(args[1]) else {
  FileHandle.standardError.write("usage: ax <pid> wait|click|type|sheet|nosheet|cancel|dump …\n".data(using: .utf8)!)
  exit(2)
}
guard AXIsProcessTrusted() else {
  FileHandle.standardError.write("ax: Accessibility permission missing for this terminal (Réglages Système › Confidentialité › Accessibilité)\n".data(using: .utf8)!)
  exit(3)
}
let pid = pid_t(pidValue)
let app = AXUIElementCreateApplication(pid)
let command = args[2]
let rest = Array(args.dropFirst(3))

func timeoutArg(_ index: Int, _ fallback: Double) -> Double { rest.count > index ? Double(rest[index]) ?? fallback : fallback }

switch command {
case "wait":
  guard rest.count >= 2 else { exit(2) }
  if poll(timeoutArg(2, 30), { find(app, rest[0], rest[1]) }) == nil {
    notFound("\(rest[0]) « \(rest[1]) »")
  }
case "click":
  guard rest.count >= 2 else { exit(2) }
  guard let el = poll(timeoutArg(2, 15), { find(app, rest[0], rest[1]) }) else {
    notFound("\(rest[0]) « \(rest[1]) »")
  }
  if !click(el, pid: pid) { print("ax: no frame for « \(rest[1]) »"); exit(1) }
case "type":
  guard rest.count >= 3 else { exit(2) }
  guard let el = poll(15, { find(app, rest[0], rest[1]) }) else {
    notFound("\(rest[0]) « \(rest[1]) »")
  }
  if !click(el, pid: pid) { print("ax: no frame for « \(rest[1]) »"); exit(1) }
  usleep(150_000)
  let focused = (attr(el, kAXFocusedAttribute) as? Bool) ?? false
  if !focused { print("ax: « \(rest[1]) » did not take focus"); exit(1) }
  if !ownsScreen(pid) { print("ax: refusing to type, PID \(pid) is not frontmost"); exit(1) }
  typeText(rest[2])
case "sheet":
  guard let s = poll(timeoutArg(0, 10), { sheet(app) }) else { print("ax: no sheet"); exit(1) }
  var buttons: [String] = []
  _ = walk(s, max: 12) { el, _ in
    if role(el) == "AXButton" { let n = name(el); if !n.isEmpty { buttons.append(n) } }
    return false
  }
  print("sheet: \(buttons.joined(separator: ", "))")
case "nosheet":
  if poll(timeoutArg(0, 5), { sheet(app) == nil ? true : nil }) == nil { print("ax: sheet still open"); exit(1) }
case "cancel":
  guard let s = sheet(app) else { print("ax: no sheet"); exit(1) }
  var cancel: AXUIElement?
  _ = walk(s, max: 12) { el, _ in
    if role(el) == "AXButton", ["cancel", "annuler", "إلغاء"].contains(where: { name(el).lowercased().contains($0) }) { cancel = el; return true }
    return false
  }
  guard let button = cancel else { print("ax: no Cancel button in the sheet"); exit(1) }
  AXUIElementPerformAction(button, kAXPressAction as CFString)
case "dump":
  let max = rest.isEmpty ? 30 : Int(rest[0]) ?? 30
  for window in windows(app) {
    _ = walk(window, max: max) { el, depth in
      let n = name(el)
      if !n.isEmpty || depth < 3 { print(String(repeating: "  ", count: depth) + role(el) + " | " + n) }
      return false
    }
  }
default:
  exit(2)
}
