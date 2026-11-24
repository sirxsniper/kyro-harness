from app import audit


def handle_request(user, action):
    result = {"user": user, "action": action, "ok": True}
    audit.record(user, action)
    return result
