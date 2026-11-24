from app import storage

AUDIT_PATH = "audit.log"


def record(user, action):
    storage.append_line(AUDIT_PATH, format_line(user, action))


def format_line(user, action):
    return f"{user}\t{action}"
