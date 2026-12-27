if command -v mise >/dev/null 2>&1; then
    if _omd_mise_hook="$(mise activate {{ .ShellName }})"; then
        eval "$_omd_mise_hook"
    fi
    unset _omd_mise_hook
fi
