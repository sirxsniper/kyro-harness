#!/bin/sh
# A desktop app (tkinter): the count resets, and the window has the button.
# The window itself is for the model to picture (screenshot with window).
. "$TASK_DIR/../../lib.sh"
py_hidden test_reset.py
finish "the counter resets from its own button"
