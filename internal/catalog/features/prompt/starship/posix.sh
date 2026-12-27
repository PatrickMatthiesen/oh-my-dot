if command -v starship >/dev/null 2>&1; then
    if _omd_starship_hook="$(starship init {{ .ShellName }})"; then
        eval "$_omd_starship_hook"
    fi
    unset _omd_starship_hook
fi
