# Register common subcommands without running Bun's profile installer.
if command -v bun >/dev/null 2>&1; then
    complete -o default -W 'add build create dev help init install link outdated pm publish remove run test unlink update upgrade x' bun
fi
