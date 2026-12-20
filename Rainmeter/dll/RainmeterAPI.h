// Rainmeter 插件 API 的最小声明 + 运行时解析。
//
// Rainmeter 的 Rm* 函数由 Rainmeter.dll 导出（官方 SDK 的 RainmeterAPI.h 用导入库链接）。
// 这里不引入 Rainmeter.lib：运行时从 Rainmeter.dll 解析真实导出的
// RmReadString / RmReadFormula / RmLog，并按官方定义实现 RmReadInt / RmReadDouble 等辅助函数。
// 注意：RmReadInt / RmReadDouble 在官方 SDK 里是内联辅助函数（转调 RmReadFormula），不是导出符号。
#pragma once
#include <windows.h>
#include <string>

#ifdef __cplusplus
#define PLUGIN_EXPORT extern "C" __declspec(dllexport)
#else
#define PLUGIN_EXPORT __declspec(dllexport)
#endif

// Rainmeter 测量插件的导出函数（签名固定）：
//   void Initialize(void** data, void* rm)
//   void Reload(void* data, void* rm, double* maxValue)
//   double Update(void* data)
//   LPCWSTR GetString(void* data)
//   void ExecuteBang(void* data, LPCWSTR args)
//   void Finalize(void* data)

enum LOGLEVEL {
  LOG_ERROR = 1,
  LOG_WARNING = 2,
  LOG_NOTICE = 3,
  LOG_DEBUG = 4,
};

namespace rmapi {

using ReadStringFn = LPCWSTR(__stdcall*)(void*, LPCWSTR, LPCWSTR, BOOL);
using ReadFormulaFn = double(__stdcall*)(void*, LPCWSTR, double);
using LogFn = void(__stdcall*)(void*, int, LPCWSTR);

// 1) 先找 Rainmeter.dll（官方 API 就在这个模块里），找不到再退回宿主 EXE
inline void* Resolve(const char* name, const char* decoratedX86) {
  HMODULE module = GetModuleHandleW(L"Rainmeter.dll");
  if (!module) module = GetModuleHandleW(nullptr);
  if (!module) return nullptr;
  void* fn = reinterpret_cast<void*>(GetProcAddress(module, name));
#ifdef _M_IX86
  if (!fn) fn = reinterpret_cast<void*>(GetProcAddress(module, decoratedX86));
#else
  (void)decoratedX86;
#endif
  return fn;
}

inline bool ApiAvailable() {
  static bool ready = [] {
    return Resolve("RmReadString", "_RmReadString@16") != nullptr;
  }();
  return ready;
}

inline LPCWSTR ReadString(void* rm, LPCWSTR option, LPCWSTR defValue) {
  static ReadStringFn fn = reinterpret_cast<ReadStringFn>(Resolve("RmReadString", "_RmReadString@16"));
  if (!fn) return defValue;
  return fn(rm, option, defValue, FALSE);
}

// 官方 RmReadFormula(rm, option, defValue)（x86 __stdcall 装饰名 _RmReadFormula@16）
inline double ReadFormula(void* rm, LPCWSTR option, double defValue) {
  static ReadFormulaFn fn = reinterpret_cast<ReadFormulaFn>(Resolve("RmReadFormula", "_RmReadFormula@16"));
  if (!fn) return defValue;
  return fn(rm, option, defValue);
}

// 与官方 SDK 的 RmReadInt / RmReadDouble 等价（它们都是 RmReadFormula 的包装）
inline int ReadInt(void* rm, LPCWSTR option, int defValue) {
  return static_cast<int>(ReadFormula(rm, option, static_cast<double>(defValue)));
}

inline double ReadDouble(void* rm, LPCWSTR option, double defValue) {
  return ReadFormula(rm, option, defValue);
}

inline void Log(void* rm, int level, LPCWSTR message) {
  static LogFn fn = reinterpret_cast<LogFn>(Resolve("RmLog", "_RmLog@12"));
  if (fn) fn(rm, level, message);
}

}  // namespace rmapi
