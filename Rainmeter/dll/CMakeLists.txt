cmake_minimum_required(VERSION 3.16)
project(MyMusicLyrics LANGUAGES CXX)

# Rainmeter 桌面歌词插件（x64 DLL，与 Rainmeter 进程架构一致）
add_library(MyMusicLyrics SHARED
  MyMusicLyrics.cpp
  BridgeService.cpp
  WebSocket.cpp
  PlaybackState.cpp
)
target_compile_features(MyMusicLyrics PRIVATE cxx_std_17)
target_compile_definitions(MyMusicLyrics PRIVATE _CRT_SECURE_NO_WARNINGS UNICODE _UNICODE)
# 源码文件是 UTF-8：MSVC 默认按系统代码页解释（CI 上是 CP1252），
# 不指定 /utf-8 会把源码里的中文字面量（L"rainmeter歌词组件"）编译成乱码
if (MSVC)
  target_compile_options(MyMusicLyrics PRIVATE /utf-8)
  # 静态链接 CRT：不依赖目标机器的 VC++ 运行库（Rainmeter 可能没装对应版本）
  cmake_policy(SET CMP0091 NEW)
  set_property(TARGET MyMusicLyrics PROPERTY MSVC_RUNTIME_LIBRARY "MultiThreaded")
endif()
target_link_libraries(MyMusicLyrics PRIVATE ws2_32)
set_target_properties(MyMusicLyrics PROPERTIES
  PREFIX ""
  OUTPUT_NAME "MyMusicLyrics"
  SUFFIX ".dll"
)
