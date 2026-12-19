# Records docs/media/demo.gif with VHS (https://github.com/charmbracelet/vhs):
#   vhs docs/media/demo.tape
# Uses demo data only (a separate demo.db in a temporary folder).

Output docs/media/demo.gif
Require ./lolstat.exe

Set Shell "powershell"
Set FontSize 15
Set Width 1600
Set Height 900
Set Padding 12
Set Theme { "background": "#0B0F16", "foreground": "#E6E6E6", "black": "#0B0F16", "brightBlack": "#4A5568", "red": "#FF4E50", "brightRed": "#FF5C7A", "green": "#3DDC84", "brightGreen": "#3DDC84", "yellow": "#C8AA6E", "brightYellow": "#F0E6D2", "blue": "#4FA3FF", "brightBlue": "#7AA7FF", "magenta": "#B57BFF", "brightMagenta": "#C77DFF", "cyan": "#0AC8B9", "brightCyan": "#4FD1C5", "white": "#E6E6E6", "brightWhite": "#FFFFFF", "cursor": "#C8AA6E", "selection": "#1F2E44" }
Set TypingSpeed 25ms

Hide
Type "$env:LOLSTAT_TRUECOLOR='1'; $env:LOLSTAT_DEMO_SPEED='12'; Remove-Item -Recurse -Force $env:TEMP\lolstat-rec -ErrorAction SilentlyContinue; ./lolstat.exe stats --demo --data-dir $env:TEMP\lolstat-rec | Out-Null; cls"
Enter
Sleep 25s
Show

Type "./lolstat.exe --demo --data-dir $env:TEMP\lolstat-rec"
Sleep 400ms
Enter

# intro, then champion select: the Draft page opens by itself
Sleep 10s
# browse the pool: the OP.GG panel follows the cursor
Down
Sleep 1800ms
Down
Sleep 1800ms
Up
Sleep 1200ms
Up
Sleep 1000ms
# search every champion
Type "/"
Sleep 300ms
Type "ez"
Sleep 2200ms
Escape
Sleep 10500ms
# our turn: hover, lock in, then runes and spells from OP.GG
Enter
Sleep 2000ms
Type "L"
Sleep 900ms
Type "L"
Sleep 2500ms
Type "R"
Sleep 2500ms
Type "F"
Sleep 3000ms
# the game starts and the Live page takes over
Sleep 6s

# Overview
Type "1"
Sleep 3s

# History: pick a game and open the full match
Type "4"
Sleep 2s
Down 3
Sleep 1s
Enter
Sleep 3s
Right
Sleep 3s
Right
Sleep 3s
Right
Sleep 2500ms
Right
Sleep 2500ms
Escape
Sleep 1s

# Players: intel on everyone met, open a dossier
Type "7"
Sleep 2500ms
Down 2
Enter
Sleep 3500ms
Escape
Sleep 1s

# Command palette
Ctrl+K
Sleep 800ms
Type "jinx"
Sleep 2s
Escape
Escape
Sleep 500ms

# Champions deep dive
Type "3"
Sleep 2s
Enter
Sleep 3s
Escape

# Trends and network
Type "5"
Sleep 2500ms
Type "6"
Sleep 2500ms
Type "2"
Sleep 3s
