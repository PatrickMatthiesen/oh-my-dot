if command -v helm >/dev/null 2>&1; then
    if _omd_helm_hook="$(helm completion {{ .ShellName }})"; then
        eval "$_omd_helm_hook"
    fi
    unset _omd_helm_hook
fi
