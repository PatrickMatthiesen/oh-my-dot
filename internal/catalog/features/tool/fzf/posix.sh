if command -v fzf >/dev/null 2>&1; then
    if _omd_fzf_hook="$(fzf --{{ .ShellName }})"; then
        eval "$_omd_fzf_hook"
    fi
    unset _omd_fzf_hook
fi
