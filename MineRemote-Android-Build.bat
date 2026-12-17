@echo off
chcp 65001 >nul
setlocal EnableDelayedExpansion
rem Mine Remote for Android - release APK build (c) octopusy
rem  - first run: makes your own signing key in Android\keystore\ (keep it; back it up)
rem  - builds MineRemote-android-release.apk and installs it to a USB-connected phone
rem  - uses the same signing key as TubeDeck (Android\keystore\)
set "ROOT=%~dp0"
set "LOG=%ROOT%remote-build-log.txt"
set "DONE=%ROOT%remote-build-result.txt"
set "APK=%ROOT%MineRemote-android-release.apk"
set "KS=%ROOT%keystore"
set "PKG=com.octopusy.mineremote"
del "%DONE%" 2>nul
echo [%date% %time%] start > "%LOG%"

set "JAVA_HOME="
for %%J in ("C:\MyData\AndroidStudio\jbr" "C:\Program Files\Android\Android Studio\jbr") do (
  if not defined JAVA_HOME if exist "%%~J\bin\java.exe" set "JAVA_HOME=%%~J"
)
set "SDK="
for %%S in ("C:\MyData\Android\Sdk" "C:\MyData\Android" "%LOCALAPPDATA%\Android\Sdk" "%ANDROID_HOME%" "%ANDROID_SDK_ROOT%") do (
  if not defined SDK if exist "%%~S\platform-tools" set "SDK=%%~S"
  if not defined SDK if exist "%%~S\platforms" set "SDK=%%~S"
)
echo JAVA_HOME=%JAVA_HOME% >> "%LOG%"
echo SDK=%SDK% >> "%LOG%"
if not defined JAVA_HOME (
  echo FAIL: java not found >> "%LOG%"
  echo FAIL java > "%DONE%"
  goto :end
)
if not defined SDK (
  echo FAIL: Android SDK not found >> "%LOG%"
  echo FAIL sdk > "%DONE%"
  goto :end
)

rem ---- signing key (made once) ----
if not exist "%KS%\keystore.properties" (
  echo 처음 한 번: 앱 서명 키를 만듭니다 ^(Android\keystore^)
  if not exist "%KS%" mkdir "%KS%"
  set "KP="
  for /f "usebackq delims=" %%p in (`powershell -NoProfile -Command "[guid]::NewGuid().ToString('N')"`) do set "KP=%%p"
  if not defined KP (
    echo FAIL: could not make key password >> "%LOG%"
    echo FAIL keystore > "%DONE%"
    goto :end
  )
  echo ---- keytool ---- >> "%LOG%"
  "%JAVA_HOME%\bin\keytool.exe" -genkeypair -keystore "%KS%\tubedeck-release.jks" -storetype PKCS12 -alias tubedeck -keyalg RSA -keysize 2048 -validity 36500 -storepass !KP! -keypass !KP! -dname "CN=TubeDeck, O=octopusy, C=KR" >> "%LOG%" 2>&1
  if errorlevel 1 (
    echo FAIL keystore > "%DONE%"
    goto :end
  )
  > "%KS%\keystore.properties" (
    echo storeFile=tubedeck-release.jks
    echo storePassword=!KP!
    echo keyAlias=tubedeck
    echo keyPassword=!KP!
  )
  set "KP="
  echo keystore created >> "%LOG%"
)

set "P=%SDK:\=\\%"
set "P=!P::=\:!"
> "%ROOT%MineRemoteAndroid\local.properties" echo sdk.dir=!P!
set "ANDROID_HOME=%SDK%"
set "PATH=%JAVA_HOME%\bin;%PATH%"

cd /d "%ROOT%MineRemoteAndroid"
echo 빌드 중... ^(몇 분 걸릴 수 있습니다^)
echo ---- gradle ---- >> "%LOG%"
call gradlew.bat assembleRelease --no-daemon --console=plain >> "%LOG%" 2>&1
if errorlevel 1 (
  echo FAIL build > "%DONE%"
  goto :end
)
copy /y "app\build\outputs\apk\release\app-release.apk" "%APK%" >> "%LOG%" 2>&1
if errorlevel 1 (
  echo FAIL copy > "%DONE%"
  goto :end
)

set "ADB=%SDK%\platform-tools\adb.exe"
if not exist "%ADB%" if exist "C:\MyData\scrcpy-win64-v4.1\adb.exe" set "ADB=C:\MyData\scrcpy-win64-v4.1\adb.exe"
set "INST=no-phone"
set "DEV="
if exist "%ADB%" (
  echo ---- adb ---- >> "%LOG%"
  "%ADB%" devices >> "%LOG%" 2>&1
  rem 실제 폰만 (가상 기기 emulator-xxxx 는 건너뜀)
  for /f "skip=1 tokens=1,2" %%a in ('"%ADB%" devices') do (
    if "%%b"=="device" (
      set "D=%%a"
      if /i not "!D:~0,9!"=="emulator-" if not defined DEV set "DEV=%%a"
    )
  )
  if defined DEV (
    echo 폰^(!DEV!^)에 설치 중...
    "%ADB%" -s !DEV! install -r "%APK%" > "%ROOT%adb-out.txt" 2>&1
    type "%ROOT%adb-out.txt" >> "%LOG%"
    findstr /c:"Success" "%ROOT%adb-out.txt" >nul
    if not errorlevel 1 (
      set "INST=installed"
    ) else (
      findstr /c:"INSTALL_FAILED_UPDATE_INCOMPATIBLE" /c:"signatures do not match" "%ROOT%adb-out.txt" >nul
      if not errorlevel 1 (
        echo.
        echo 폰에 있는 Mine 리모컨은 다른 서명이라 그대로 업데이트할 수 없습니다.
        echo 지우고 새로 설치하면 저장된 PC 목록이 지워집니다.
        echo ^(PC는 다시 찾아서 연결하면 됩니다^)
        choice /c YN /m "지우고 새로 설치할까요"
        if errorlevel 2 (
          set "INST=needs-uninstall"
        ) else (
          "%ADB%" -s !DEV! uninstall %PKG% >> "%LOG%" 2>&1
          "%ADB%" -s !DEV! install "%APK%" > "%ROOT%adb-out.txt" 2>&1
          type "%ROOT%adb-out.txt" >> "%LOG%"
          findstr /c:"Success" "%ROOT%adb-out.txt" >nul
          if not errorlevel 1 (set "INST=installed-fresh") else (set "INST=install-failed")
        )
      ) else (
        set "INST=install-failed"
      )
    )
    del "%ROOT%adb-out.txt" 2>nul
  )
)
echo OK apk !INST! > "%DONE%"

:end
echo [%date% %time%] end >> "%LOG%"
echo.
type "%DONE%"
if exist "%APK%" echo APK: %APK%
echo.
pause
