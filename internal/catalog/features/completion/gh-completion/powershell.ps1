if (Get-Command gh -ErrorAction SilentlyContinue) {
    $omdHook = gh completion -s powershell | Out-String
    if ($LASTEXITCODE -eq 0 -and $omdHook) {
        Invoke-Expression $omdHook
    }
    Remove-Variable omdHook
}
