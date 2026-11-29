package permission

// CheckList is what a workflow, verify or try_checks call gives to run, as
// the checker judges it: the checks a workflow start with a plan file or a
// change of checks sets, verify's own checks, or try_checks' commands. A permission box shows
// these, so what the user reads is what was judged. Any other call gives
// none.
func CheckList(tool string, args map[string]any) []string {
	switch tool {
	case "workflow", "verify":
		return checkLines(tool, args)
	case "try_checks":
		return listArg(args["checks"])
	}
	return nil
}
