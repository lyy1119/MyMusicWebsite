cmake_minimum_required(VERSION 3.16)
project(MyMusicLyrics LANGUAGES CXX)

# Rainmeter 桌面歌词插件（x64 DLL，与 Rainmeter 进程架构一致）
add_library(MyMusicLyrics SHARED MyMusicLyrics.cpp)
target_compile_features(MyMusicLyrics PRIVATE cxx_std_17)
target_compile_definitions(MyMusicLyrics PRIVATE _CRT_SECURE_NO_WARNINGS UNICODE _UNICODE)
target_link_libraries(MyMusicLyrics PRIVATE ws2_32)
set_target_properties(MyMusicLyrics PROPERTIES
  PREFIX ""
  OUTPUT_NAME "MyMusicLyrics"
  SUFFIX ".dll"
)
