Option Explicit

Dim shell, fso, appData, exePath
Set shell = CreateObject("WScript.Shell")
Set fso = CreateObject("Scripting.FileSystemObject")

appData = shell.ExpandEnvironmentStrings("%LOCALAPPDATA%")
exePath = appData & "\Programs\antigravity\Antigravity.exe"
If WScript.Arguments.Count > 0 Then
    exePath = WScript.Arguments(0)
End If

If Not fso.FileExists(exePath) Then
    MsgBox "Antigravity.exe was not found at:" & vbCrLf & exePath, 16, "Antigravity"
    WScript.Quit 1
End If

On Error Resume Next
shell.Run "schtasks.exe /Run /TN ""Antigravity DeepSeek Bridge""", 0, False
On Error GoTo 0
WScript.Sleep 1500

shell.Environment("PROCESS")("CLOUD_CODE_URL") = "http://127.0.0.1:8198"
shell.Run Chr(34) & exePath & Chr(34), 1, False
