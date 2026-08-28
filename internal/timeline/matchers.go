package timeline

import "strings"

type evctx struct {
	raw   string
	lower string
}

func newEvctx(text string) evctx {
	return evctx{raw: text, lower: strings.ToLower(text)}
}

type eventTypeRule struct {
	ID    string
	Type  string
	Match func(evctx) bool
}

var eventTypeRules = []eventTypeRule{
	{ID: "event.auth_failure", Type: "auth_failure", Match: matchesAuthFailure},
	{ID: "event.auth_success", Type: "auth_success", Match: matchesAuthSuccess},
	{ID: "event.process_exec", Type: "process_exec", Match: matchesProcessExec},
	{ID: "event.file_create", Type: "file_create", Match: matchesFileCreate},
	{ID: "event.file_modify", Type: "file_modify", Match: matchesFileModify},
	{ID: "event.file_delete", Type: "file_delete", Match: matchesFileDelete},
	{ID: "event.log_cleared", Type: "log_cleared", Match: matchesLogClear},
	{ID: "event.service_install", Type: "service_install", Match: matchesServiceInstall},
	{ID: "event.scheduled_task", Type: "scheduled_task", Match: matchesScheduledTask},
	{ID: "event.registry_persist", Type: "registry_persist", Match: matchesRegistryPersist},
	{ID: "event.net_connection", Type: "net_connection", Match: matchesNetConnection},
	{ID: "event.data_staging", Type: "data_staging", Match: matchesDataStaging},
	{ID: "event.exfiltration", Type: "exfiltration", Match: matchesExfilHint},
	{ID: "event.encryption", Type: "encryption", Match: matchesEncryptionArtifact},
	{ID: "event.ransom_note", Type: "ransom_note", Match: matchesRansomNote},
	{ID: "event.account_created", Type: "account_created", Match: matchesAccountCreated},
	{ID: "event.privilege_escalation", Type: "privilege_escalation", Match: matchesPrivilegeEscalation},
	{ID: "event.persistence", Type: "registry_persist", Match: matchesPersistence},
	{ID: "event.lateral_movement", Type: "net_connection", Match: matchesLateralMovement},
}

func containsAny(lower string, needles []string) bool {
	for _, n := range needles {
		if strings.Contains(lower, n) {
			return true
		}
	}
	return false
}

func matchesAuthFailure(c evctx) bool {
	return containsAny(c.lower, []string{
		"failed password", "authentication failure", "failed login", "logon failure",
		"eventid 4625", "event id 4625", "status 0xc000006d", "invalid user", "auth fail",
	})
}

func matchesAuthSuccess(c evctx) bool {
	return containsAny(c.lower, []string{
		"accepted password", "successful login", "logon success", "eventid 4624",
		"event id 4624", "session opened", "authentication success",
	})
}

func matchesFileDelete(c evctx) bool {
	return containsAny(c.lower, []string{
		"file deleted", "file_delete", "unlink ", "eventid 4660", "event id 4660",
		"rm -rf", "deleted file", "remove-item",
	})
}

func matchesLogClear(c evctx) bool {
	return containsAny(c.lower, []string{
		"event log was cleared", "audit log cleared", "wevtutil cl", "eventid 1102",
		"event id 1102", "eventid 104", "log cleared", "cleared the security log",
	})
}

func matchesPersistence(c evctx) bool {
	return containsAny(c.lower, []string{
		`currentversion\run`, "currentversion/run", "crontab", "startup folder",
		"userinit", "winlogon\\shell", "services.exe",
	})
}

func matchesExfilHint(c evctx) bool {
	return containsAny(c.lower, []string{
		"exfil", "upload to", "ftp put", "curl -t", "dns tunneling",
		"copy to usb", "staged for transfer", "exfiltration",
	})
}

func matchesEncryptionArtifact(c evctx) bool {
	return containsAny(c.lower, []string{
		".encrypted", "vssadmin delete", "cipher.exe", "ransom", "aes-256",
		"files have been encrypted",
	})
}

func matchesLateralMovement(c evctx) bool {
	return containsAny(c.lower, []string{
		"psexec", "wmic /node", "winrm", "logon type 3", "lateral movement",
		"rdp to", "ssh to", "pass-the-hash",
	})
}

func matchesProcessExec(c evctx) bool {
	return containsAny(c.lower, []string{
		"process created", "eventid 4688", "event id 4688", "execve", "process_exec",
		"cmd.exe /c", "powershell.exe -",
	})
}

func matchesFileCreate(c evctx) bool {
	return containsAny(c.lower, []string{"file created", "new file", "file_create", "created file"})
}

func matchesFileModify(c evctx) bool {
	return containsAny(c.lower, []string{"file modified", "file_modify", "wrote to file", "modified file"})
}

func matchesServiceInstall(c evctx) bool {
	return containsAny(c.lower, []string{"service installed", "sc create", "new service", "eventid 7045"})
}

func matchesScheduledTask(c evctx) bool {
	return containsAny(c.lower, []string{"schtasks", "scheduled task", "/create /tn", "task scheduler"})
}

func matchesRegistryPersist(c evctx) bool {
	return containsAny(c.lower, []string{`currentversion\run`, "registry persist", "run key"})
}

func matchesNetConnection(c evctx) bool {
	return containsAny(c.lower, []string{"network connection", "eventid 5156", "outbound connection", "connected to"})
}

func matchesDataStaging(c evctx) bool {
	return containsAny(c.lower, []string{"data staging", "copied to", "7z a", "compress to", "staging"})
}

func matchesRansomNote(c evctx) bool {
	return containsAny(c.lower, []string{"your files have been", "decrypt your", "bitcoin ransom", "readme.txt"})
}

func matchesAccountCreated(c evctx) bool {
	return containsAny(c.lower, []string{"net user /add", "user created", "eventid 4720", "account created"})
}

func matchesPrivilegeEscalation(c evctx) bool {
	return containsAny(c.lower, []string{"assigned to administrators", "sedebugprivilege", "eventid 4672", "privilege escalation"})
}

func EvaluateEventTypes(c evctx) []typeHit {
	var hits []typeHit
	for _, r := range eventTypeRules {
		if r.Match(c) {
			hits = append(hits, typeHit{Type: r.Type, RuleID: r.ID, Conf: 1.0, Kind: "rule"})
		}
	}
	return hits
}
