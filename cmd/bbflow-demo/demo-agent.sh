#!/bin/sh
# Simulated agent tool for the bbflow demo instance. It reads lines and prints fixed
# replies. It calls no model and uses no network.
#
# Usage:
#   sh demo-agent.sh                    Chat mode.
#   sh demo-agent.sh --detail           Chat mode. Each reply has many lines.
#   sh demo-agent.sh --busy             Print one progress line each second.
set -u

say() {
    printf '%s\n' "$*"
}

say 'demo-agent (simulated). No model. No network.'
say "Workspace: $(pwd)"

if [ "${1:-}" = --busy ]; then
    say 'Busy mode. Press Ctrl+C to stop.'
    step=0
    while :; do
        step=$((step + 1))
        say "step $step: simulated work in progress"
        sleep 1
    done
fi

detail=
if [ "${1:-}" = --detail ]; then
    detail=1
fi

# detail_reply prints a reply that is longer than one screen.
detail_reply() {
    step=0
    while [ "$step" -lt 36 ]; do
        step=$((step + 1))
        case $((step % 4)) in
        1) say "- Read internal/orbit/part$step.go" ;;
        2) say "    $((step * 7 + 20)) lines" ;;
        3) say "- Search \"period\" in internal/orbit" ;;
        0) say "    $((step / 4)) matches" ;;
        esac
    done
}

# read_byte prints one input byte as two hexadecimal digits. It prints nothing at the
# end of the input, or when the terminal has no byte in its wait time.
read_byte() {
    dd bs=1 count=1 2>/dev/null | od -An -tx1 | tr -d ' \n'
}

# read_key prints the name of the next key. The terminal must give each byte at once.
read_key() {
    case $(read_byte) in
    1b)
        # An arrow key sends two more bytes at once. Escape sends no more bytes.
        stty min 0 time 1
        rest=$(read_byte)$(read_byte)
        stty min 1 time 0
        case $rest in
        5b41 | 4f41) say Up ;;
        5b42 | 4f42) say Down ;;
        5b43 | 4f43) say Right ;;
        5b44 | 4f44) say Left ;;
        5b5a) say Shift+Tab ;;
        '') say Escape ;;
        *) say other ;;
        esac
        ;;
    0d | 0a) say Enter ;;
    09) say Tab ;;
    03) say Ctrl+C ;;
    '') say end ;;
    *) say other ;;
    esac
}

# choose shows a list of choices, as an agent does when it asks for a permission. Up
# and Down move the mark. Enter selects. Escape and Ctrl+C cancel. The line below the
# list names the last key, also a key without effect.
choose() {
    saved=$(stty -g)
    stty -icanon -echo -isig min 1 time 0
    say 'Apply the simulated change? Up and Down move. Enter selects. Escape cancels.'
    choice=1
    key=none
    while :; do
        number=0
        for label in 'Yes' 'Yes, and do not ask again' 'No'; do
            number=$((number + 1))
            if [ "$number" -eq "$choice" ]; then
                printf '\033[7m> %s. %s\033[0m\033[K\n' "$number" "$label"
            else
                printf '  %s. %s\033[K\n' "$number" "$label"
            fi
        done
        printf 'Last key: %s\033[K\n' "$key"
        key=$(read_key)
        case $key in
        Up) [ "$choice" -gt 1 ] && choice=$((choice - 1)) ;;
        Down) [ "$choice" -lt 3 ] && choice=$((choice + 1)) ;;
        Enter) break ;;
        Escape | Ctrl+C | end)
            choice=0
            break
            ;;
        esac
        # Draw the list again in its rows.
        printf '\033[4A'
    done
    stty "$saved"
    if [ "$choice" -eq 0 ]; then
        say "Canceled with $key."
    else
        say "Selected choice $choice."
    fi
}

say 'Commands: /work, /edit, /choose, /exit. Other text gets a fixed reply.'
turn=0
while :; do
    printf 'demo> '
    IFS= read -r line || break
    turn=$((turn + 1))
    case $line in
    /exit)
        break
        ;;
    /work)
        for step in 1 2 3 4 5 6; do
            say "step $step of 6: simulated work"
            sleep 0.5
        done
        say 'Work complete.'
        ;;
    /choose)
        choose
        ;;
    /edit)
        say "- demo-agent note $turn" >> demo-agent-notes.md
        say 'Added one line to demo-agent-notes.md. See the Changes pane.'
        ;;
    '')
        ;;
    *)
        sleep 0.2
        say "Turn $turn. Simulated reply to: $line"
        if [ -n "$detail" ]; then
            detail_reply
        fi
        say 'A real agent would read the workspace and answer here.'
        ;;
    esac
done
say 'Goodbye.'
