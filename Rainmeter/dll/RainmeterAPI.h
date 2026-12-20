// Rainmeter 插件 API 的最小声明（与官方 SDK 的 RainmeterAPI.h 保持一致）。
// 为了不依赖官方 SDK 头文件即可编译，这里只声明本插件用到的几个函数。
#pragma once
#include <windows.h>

#ifdef __cplusplus
#define PLUGIN_EXPORT extern "C" __declspec(dllexport)
#else
#define PLUGIN_EXPORT __declspec(dllexport)
#endif

// Rainmeter 导出（插件测量函数的固定签名）
// void Initialize(void** data, void* rm)
// void Reload(void* data, void* rm, double* maxValue)
// double Update(void* data)
// LPCWSTR GetString(void* data)
// void ExecuteBang(void* data, LPCWSTR args)
// void Finalize(void* data)

enum LOGLEVEL {
  LOG_ERROR = 1,
  LOG_WARNING = 2,
  LOG_NOTICE = 3,
  LOG_DEBUG = 4,
};

#ifdef __cplusplus
extern "C" {
#endif

__declspec(dllimport) LPCWSTR __stdcall RmReadString(
    void* rm, LPCWSTR option, LPCWSTR defValue, BOOL replaceMeasures);
__declspec(dllimport) int __stdcall RmReadInt(void* rm, LPCWSTR option, int defValue);
__declspec(dllimport) double __stdcall RmReadDouble(void* rm, LPCWSTR option, double defValue);
__declspec(dllimport) void __stdcall RmLog(void* rm, int level, LPCWSTR message);
__declspec(dllimport) void __stdcall RmLogF(void* rm, int level, LPCWSTR format, ...);
__declspec(dllimport) LPCWSTR __stdcall RmGetMeasureName(void* rm);
__declspec(dllimport) void* __stdcall RmGetSkin(void* rm);
__declspec(dllimport) LPCWSTR __stdcall RmGetSkinName(void* rm);
__declspec(dllimport) void __stdcall RmExecute(void* skin, LPCWSTR command);

#ifdef __cplusplus
}
#endif
