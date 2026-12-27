if command -v atuin >/dev/null 2>&1; then
    if _omd_atuin_hook="$(atuin init {{ .ShellName }})"; then
        eval "$_omd_atuin_hook"
    fi
    unset _omd_atuin_hook
fi
