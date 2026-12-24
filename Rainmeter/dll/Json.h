#pragma once
#include <cctype>
#include <cstdlib>
#include <string>
#include <vector>

namespace lyrics {

/* ------------------------------ 最小 JSON 解析 ------------------------------ */

struct JValue {
  enum Kind { NUL, BOOL, NUM, STR, ARR, OBJ } kind = NUL;
  bool b = false;
  double n = 0;
  std::string s;
  std::vector<JValue> a;
  std::vector<std::pair<std::string, JValue>> o;

  const JValue* get(const std::string& key) const {
    if (kind != OBJ) return nullptr;
    for (const auto& kv : o) {
      if (kv.first == key) return &kv.second;
    }
    return nullptr;
  }
};

struct JParser {
  const std::string& text;
  size_t pos = 0;
  explicit JParser(const std::string& t) : text(t) {}

  void SkipWs() {
    while (pos < text.size() && (text[pos] == ' ' || text[pos] == '\n' ||
                                 text[pos] == '\r' || text[pos] == '\t')) {
      ++pos;
    }
  }

  static void AppendUtf8(std::string& out, unsigned int cp) {
    if (cp <= 0x7F) {
      out.push_back((char)cp);
    } else if (cp <= 0x7FF) {
      out.push_back((char)(0xC0 | (cp >> 6)));
      out.push_back((char)(0x80 | (cp & 0x3F)));
    } else if (cp <= 0xFFFF) {
      out.push_back((char)(0xE0 | (cp >> 12)));
      out.push_back((char)(0x80 | ((cp >> 6) & 0x3F)));
      out.push_back((char)(0x80 | (cp & 0x3F)));
    } else {
      out.push_back((char)(0xF0 | (cp >> 18)));
      out.push_back((char)(0x80 | ((cp >> 12) & 0x3F)));
      out.push_back((char)(0x80 | ((cp >> 6) & 0x3F)));
      out.push_back((char)(0x80 | (cp & 0x3F)));
    }
  }

  bool ParseString(std::string& out) {
    if (pos >= text.size() || text[pos] != '"') return false;
    ++pos;
    out.clear();
    while (pos < text.size()) {
      char c = text[pos++];
      if (c == '"') return true;
      if (c == '\\') {
        if (pos >= text.size()) return false;
        char e = text[pos++];
        switch (e) {
          case '"': out.push_back('"'); break;
          case '\\': out.push_back('\\'); break;
          case '/': out.push_back('/'); break;
          case 'b': out.push_back('\b'); break;
          case 'f': out.push_back('\f'); break;
          case 'n': out.push_back('\n'); break;
          case 'r': out.push_back('\r'); break;
          case 't': out.push_back('\t'); break;
          case 'u': {
            if (pos + 4 > text.size()) return false;
            unsigned int cp = 0;
            for (int i = 0; i < 4; ++i) {
              char h = text[pos++];
              cp <<= 4;
              if (h >= '0' && h <= '9') cp |= (unsigned int)(h - '0');
              else if (h >= 'a' && h <= 'f') cp |= (unsigned int)(h - 'a' + 10);
              else if (h >= 'A' && h <= 'F') cp |= (unsigned int)(h - 'A' + 10);
              else return false;
            }
            AppendUtf8(out, cp);
            break;
          }
          default: return false;
        }
      } else {
        out.push_back(c);
      }
    }
    return false;
  }

  bool ParseValue(JValue& out, int depth) {
    if (depth > 12) return false;
    SkipWs();
    if (pos >= text.size()) return false;
    char c = text[pos];
    if (c == '{') {
      ++pos;
      out.kind = JValue::OBJ;
      SkipWs();
      if (pos < text.size() && text[pos] == '}') { ++pos; return true; }
      while (true) {
        SkipWs();
        std::string key;
        if (!ParseString(key)) return false;
        SkipWs();
        if (pos >= text.size() || text[pos] != ':') return false;
        ++pos;
        JValue val;
        if (!ParseValue(val, depth + 1)) return false;
        out.o.emplace_back(key, std::move(val));
        SkipWs();
        if (pos < text.size() && text[pos] == ',') { ++pos; continue; }
        if (pos < text.size() && text[pos] == '}') { ++pos; return true; }
        return false;
      }
    }
    if (c == '[') {
      ++pos;
      out.kind = JValue::ARR;
      SkipWs();
      if (pos < text.size() && text[pos] == ']') { ++pos; return true; }
      while (true) {
        JValue val;
        if (!ParseValue(val, depth + 1)) return false;
        out.a.push_back(std::move(val));
        SkipWs();
        if (pos < text.size() && text[pos] == ',') { ++pos; continue; }
        if (pos < text.size() && text[pos] == ']') { ++pos; return true; }
        return false;
      }
    }
    if (c == '"') {
      out.kind = JValue::STR;
      return ParseString(out.s);
    }
    if (c == 't' && text.compare(pos, 4, "true") == 0) {
      pos += 4; out.kind = JValue::BOOL; out.b = true; return true;
    }
    if (c == 'f' && text.compare(pos, 5, "false") == 0) {
      pos += 5; out.kind = JValue::BOOL; out.b = false; return true;
    }
    if (c == 'n' && text.compare(pos, 4, "null") == 0) {
      pos += 4; out.kind = JValue::NUL; return true;
    }
    size_t start = pos;
    if (pos < text.size() && (text[pos] == '-' || text[pos] == '+')) ++pos;
    while (pos < text.size() && (isdigit((unsigned char)text[pos]) || text[pos] == '.' ||
                                 text[pos] == 'e' || text[pos] == 'E' ||
                                 text[pos] == '+' || text[pos] == '-')) {
      ++pos;
    }
    if (pos == start) return false;
    out.kind = JValue::NUM;
    out.n = atof(text.substr(start, pos - start).c_str());
    return true;
  }
};


}  // namespace lyrics
