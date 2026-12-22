package cmd

func unarchive(c *Context, args []string) error { return c.setArchived("unarchive", false, args) }
