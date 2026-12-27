if command -v zoxide >/dev/null 2>&1; then
    if _omd_zoxide_hook="$(zoxide init {{ .ShellName }})"; then
        eval "$_omd_zoxide_hook"
    fi
    unset _omd_zoxide_hook
fi
