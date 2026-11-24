def write_audit(user, action):
    """The old audit writer."""
    with open("audit.log", "a") as f:
        f.write(f"{user} {action}\n")
