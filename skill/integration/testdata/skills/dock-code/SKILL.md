---
name: dock-code
description: Finds the dock code of an order, which the warehouse prints on its parcels.
---

# Dock codes

Run the script `scripts/dock-code` with two arguments, the order's number and how many parcels it has:

    scripts/dock-code 10001 2

It prints the code. A code can't be worked out in any other way, so never give one that the script
didn't print. Give the code exactly as printed.
