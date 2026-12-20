#!/usr/bin/env node
/**
 * 检查「React Hook 调用出现在提前 return 之后」这类问题。
 *
 * 这类代码在构建期不会报错，但运行时会让两次渲染的 hooks 数量不同，
 * React 直接抛 #310（Rendered more hooks than during the previous render）。
 * 用 TypeScript 自带解析器做静态扫描，不引入额外依赖。
 */
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import ts from 'typescript';

const SRC_DIR = new URL('../src', import.meta.url).pathname;
const HOOK_RE = /^use[A-Z0-9]/;

/** 递归收集 .ts/.tsx 文件 */
function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const full = join(dir, name);
    if (statSync(full).isDirectory()) walk(full, out);
    else if (/\.(ts|tsx)$/.test(name) && !name.endsWith('.d.ts')) out.push(full);
  }
  return out;
}

/** 判断语句是否是「顶层 return」或「if (...) return」这类提前退出。 */
function isEarlyExit(stmt) {
  if (ts.isReturnStatement(stmt)) return true;
  if (ts.isIfStatement(stmt)) {
    const then = stmt.thenStatement;
    if (ts.isReturnStatement(then)) return true;
    if (ts.isBlock(then) && then.statements.some((s) => ts.isReturnStatement(s))) return true;
  }
  return false;
}

/** 语句里是否调用了 hook。 */
function collectHooks(node, hooks = []) {
  if (ts.isCallExpression(node) && ts.isIdentifier(node.expression) && HOOK_RE.test(node.expression.text)) {
    hooks.push({ name: node.expression.text, pos: node.getStart() });
  }
  // 注意：forEachChild 会把回调的返回值当作「是否跳过后续子节点」，
  // 所以这里必须用块体丢弃返回值，否则递归只走第一个子节点，深处的 hook 会被漏掉。
  ts.forEachChild(node, (child) => {
    collectHooks(child, hooks);
  });
  return hooks;
}

const problems = [];

for (const file of walk(SRC_DIR)) {
  const text = readFileSync(file, 'utf8');
  const sf = ts.createSourceFile(file, text, ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);

  const visit = (node) => {
    // 只看函数体是代码块（函数组件 / 自定义 hook）
    if ((ts.isFunctionDeclaration(node) || ts.isArrowFunction(node) || ts.isFunctionExpression(node)) && node.body && ts.isBlock(node.body)) {
      let exited = null;
      for (const stmt of node.body.statements) {
        if (exited) {
          const hooks = collectHooks(stmt);
          for (const hook of hooks) {
            const { line } = sf.getLineAndCharacterOfPosition(hook.pos);
            const { line: exitLine } = sf.getLineAndCharacterOfPosition(exited);
            problems.push({
              file: relative(process.cwd(), file),
              line: line + 1,
              message: `${hook.name}() 在提前 return（第 ${exitLine + 1} 行）之后调用，会让两次渲染的 hooks 数量不一致（React #310）`,
            });
          }
        }
        if (!exited && isEarlyExit(stmt)) exited = stmt.getStart();
      }
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
}

if (problems.length > 0) {
  console.error('✗ 发现 Hook 调用位置问题：');
  for (const p of problems) console.error(`  ${p.file}:${p.line}  ${p.message}`);
  process.exit(1);
}
console.log('✓ Hook 调用位置检查通过');
