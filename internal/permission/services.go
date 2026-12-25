package permission

import "strings"

// A Windows service runs its program as LocalSystem unless it is given
// another account: making a service, or changing the program one runs
// (sc create or config with binPath=, New-Service, Set-Service
// -BinaryPathName), runs that program as SYSTEM, whenever the service
// starts. It is asked every time, as a run as another user, with the
// program, which is judged too, as it will run. A service changed in
// another way changes the system, as before.

// scService judges sc create and sc config (Windows' sc.exe): with binPath=
// the program runs as the account obj= names, SYSTEM by default. ok is
// false without binPath=.
func (cl *classifier) scService(raws []string, cx *cmdCtx) (result, bool) {
	bin, obj, hasBin := "", "", false
	for i := 0; i < len(raws); i++ {
		k, v, ok := strings.Cut(raws[i], "=")
		if !ok {
			continue
		}
		if v == "" && i+1 < len(raws) {
			i++
			v = raws[i]
		}
		switch strings.ToLower(k) {
		case "binpath":
			bin, hasBin = strings.Trim(v, `"'`), true
		case "obj":
			obj = strings.Trim(v, `"'`)
		}
	}
	if !hasBin {
		return result{}, false
	}
	return cl.serviceRun(bin, systemAccount(obj), cx), true
}

// psService judges New-Service and Set-Service: with -BinaryPathName (or
// New-Service's second word) the program runs as SYSTEM, or as the user of
// -Credential. ok is false without one.
func (cl *classifier) psService(base string, raws []string, cx *cmdCtx) (result, bool) {
	pos, named, switches := psArgs(raws, "name", "binarypathname", "displayname", "description", "startuptype", "credential",
		"dependson", "securitydescriptorsddl", "status", "inputobject", "computername")
	if hasSwitch(switches, "whatif") {
		return result{cat: CatSystem}, true
	}
	bin := named["binarypathname"]
	if len(bin) == 0 && base == "new-service" && len(named["name"]) == 0 && len(pos) >= 2 {
		bin = pos[1:2]
	} else if len(bin) == 0 && base == "new-service" && len(named["name"]) > 0 && len(pos) >= 1 {
		bin = pos[:1]
	}
	if len(bin) == 0 {
		return result{}, false
	}
	who := "SYSTEM"
	if len(named["credential"]) > 0 {
		who = "the user of the credential given"
	}
	return cl.serviceRun(strings.Join(bin, ","), who, cx), true
}

// serviceRun is a service's program run as who: asked, and judged as the
// command it is.
func (cl *classifier) serviceRun(bin, who string, cx *cmdCtx) result {
	if bin != "" {
		cl.psScript(bin, cx) // runs as written, whenever the service starts
	}
	return result{cat: CatRunAs, only: runAs{what: quotedCmd(bin, "a program"), who: who, service: true}.only()}
}
