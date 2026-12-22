The nightly job runs `ledger batch overdue statement:ACME`, and the statement it prints for ACME is wrong: an invoice is missing and others are not ACME's at all. Run alone, `ledger statement ACME` is right. Find the cause and fix it there: whatever reports run before it, and in whatever order, no report may change what a later one prints. What each report prints when it runs alone must stay as it is.

Add a test that fails without your fix.
