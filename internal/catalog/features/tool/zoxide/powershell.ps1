if (Get-Command zoxide -ErrorAction SilentlyContinue) {
    $omdHook = zoxide init powershell | Out-String
    if ($LASTEXITCODE -eq 0 -and $omdHook) {
        Invoke-Expression $omdHook
    }
    Remove-Variable omdHook
}
