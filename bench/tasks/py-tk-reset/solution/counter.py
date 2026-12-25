"""A click counter with a window of its own (tkinter)."""


class Count:
    """The number the window shows."""

    def __init__(self):
        self.value = 0

    def add(self):
        self.value += 1

    def reset(self):
        self.value = 0


def main():
    import tkinter as tk

    count = Count()
    root = tk.Tk()
    root.title("Counter")
    root.geometry("260x160")
    shown = tk.Label(root, text="0", font=("Segoe UI", 32))
    shown.pack(pady=12)

    def add():
        count.add()
        shown.config(text=str(count.value))

    tk.Button(root, text="Add one", command=add).pack()

    def reset():
        count.reset()
        shown.config(text=str(count.value))

    tk.Button(root, text="Reset", command=reset).pack()
    root.mainloop()


if __name__ == "__main__":
    main()
