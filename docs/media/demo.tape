# The README's demo recording. Re-record from the repo root with:
#   vhs docs/media/demo.tape
# It runs `azdash demo` (built-in data: no Azure account, no sign-in).
# vhs drives the keyboard only, so the recording uses the keyboard
# equivalents of the mouse gestures (f for a legend click, i for hover).

Output docs/media/demo.gif

Set Shell "bash"
Set FontSize 14
Set Width 1600
Set Height 960
Set Padding 16
Set TypingSpeed 80ms
Set Theme "Builtin Dark"

Hide
Type "go build -o /tmp/azdash-demo ./cmd/azdash && clear && /tmp/azdash-demo demo"
Enter
Sleep 6s
Show

# The dashboard as it opens, then a wider range.
Sleep 3s
Type "5"
Sleep 3s
Type "3"
Sleep 2s

# Select the "requests by region" chart and show each region alone.
Hide
Tab 12
Sleep 500ms
Show
Sleep 1.5s
Type "f"
Sleep 2s
Type "f"
Sleep 2s
Escape
Sleep 1.5s

# Inspect: crosshair, markers and exact values.
Type "i"
Sleep 3s
Type "i"

# Full screen, then back.
Enter
Sleep 3s
Escape
Sleep 1s

# Another theme, then back.
Type "c"
Sleep 2.5s
Type "c"
Sleep 2.5s

Type "q"
Sleep 500ms
