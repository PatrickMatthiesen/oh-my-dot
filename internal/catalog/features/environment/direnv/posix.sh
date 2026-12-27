if command -v direnv >/dev/null 2>&1; then
    if _omd_direnv_hook="$(direnv hook {{ .ShellName }})"; then
        eval "$_omd_direnv_hook"
    fi
    unset _omd_direnv_hook
fi
