Every module in `ledger/exporters/` has its own code for writing money, dates and names. Move it to a new module `ledger/formatting.py` with one function each, `money`, `date` and `name`, that all four exporters call, with parameters for what differs between them. After that no exporter does such formatting itself any more.

Banks and tax offices read these files: they must stay the same to the byte, for every input. Add tests for `formatting.py`.
