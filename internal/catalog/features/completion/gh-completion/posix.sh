if command -v gh >/dev/null 2>&1; then
    if _omd_gh_hook="$(gh completion -s {{ .ShellName }})"; then
        eval "$_omd_gh_hook"
    fi
    unset _omd_gh_hook
fi
