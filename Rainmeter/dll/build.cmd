@echo off
REM 需要 Visual Studio 2019/2022 的 C++ 工具链（或 Build Tools）+ CMake
setlocal
cmake -S "%~dp0" -B "%~dp0build" -A x64 || exit /b 1
cmake --build "%~dp0build" --config Release || exit /b 1
echo.
echo 构建完成：%~dp0build\Release\MyMusicLyrics.dll
