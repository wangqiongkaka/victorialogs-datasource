#!/usr/bin/env bash
# 在克隆后的仓库中运行 bash scripts/setup-git.sh，只配置本地 Git。
set -euo pipefail

cd "$(dirname "$0")/.."
git_dir=$(git rev-parse --git-common-dir)
yy_config="$git_dir/config-yy"
include_key=includeIf.onbranch:yy-1.0.0.path

fail() {
    echo "$1" >&2
    exit 1
}

require_value() {
    local value=$1
    if [[ -z $value ]]; then
        read -r -p "请输入$2：" value || fail "输入中断，未修改配置。"
    fi
    [[ $value =~ [^[:space:]] ]] || fail "$2不能为空。"
    printf '%s\n' "$value"
}

# 跳过当前分支的条件配置，避免把 YY 署名用作个人身份。
personal() {
    git config --local --no-includes --get "$1" || git config --global --includes --get "$1" || true
}

[[ ! -L $yy_config ]] || fail "请先检查 config-yy 符号链接。"
include=$(git config --local --get-all "$include_key" || true)
[[ -z $include || $include == config-yy ]] || fail "yy-1.0.0 已有其他身份配置，请先检查。"

origin=$(require_value "$(git config --local --get remote.origin.url || true)" "GitHub 仓库地址")
[[ $origin =~ ^(https://github\.com/|git@github\.com:|ssh://git@github\.com/)[^/[:space:]]+/[^/[:space:]]+/?$ ]] ||
    fail "origin 不是 GitHub 地址。如果从 YY 克隆，请先执行 git remote rename origin yy 再运行。"
yy=$(require_value "$(git config --local --get remote.yy.url || true)" "YY 仓库地址")
[[ $yy != "$origin" && $yy =~ ^(https://[^/@[:space:]]+/|ssh://[^/[:space:]]+/|git@[^:[:space:]]+:)[^[:space:]]+$ ]] ||
    fail "请使用独立的 YY 仓库地址，支持不含凭据的 HTTPS 地址或 SSH 地址。"

name=$(require_value "$(personal user.name)" "个人提交姓名")
email=$(require_value "$(personal user.email)" "个人提交邮箱")
yy_name=$(require_value "$(git config --file "$yy_config" --get user.name || true)" "YY 提交姓名")
yy_email=$(require_value "$(git config --file "$yy_config" --get user.email || true)" "YY 提交邮箱")

for address in "$email" "$yy_email"; do
    [[ $address =~ ^[^@[:space:]]+@[^@[:space:]]+$ ]] || fail "请检查提交邮箱，未修改配置。"
done

git remote get-url origin >/dev/null 2>&1 || git remote add origin "$origin"
git remote get-url yy >/dev/null 2>&1 || git remote add yy "$yy"

for branch in main dev yy-1.0.0; do
    remote=origin
    if [[ $branch == yy-1.0.0 ]]; then
        remote=yy
    fi
    git config --local "branch.$branch.remote" "$remote"
    git config --local "branch.$branch.pushRemote" "$remote"
    git config --local "branch.$branch.merge" "refs/heads/$branch"
done

git config --file "$yy_config" user.name "$yy_name"
git config --file "$yy_config" user.email "$yy_email"
# 条件配置必须在默认身份之后加载。
if [[ -n $include ]]; then
    git config --local --unset-all "$include_key"
fi
git config --local user.name "$name"
git config --local user.email "$email"
git config --local "$include_key" config-yy

if [[ $(git branch --show-current) == yy-1.0.0 ]]; then
    name=$yy_name
    email=$yy_email
fi
[[ $(git config user.name) == "$name" && $(git config user.email) == "$email" ]] ||
    fail "当前分支的提交身份未生效，请检查其他 Git 配置。"

echo "已配置 main → origin/main、dev → origin/dev、yy-1.0.0 → yy/yy-1.0.0。"
echo "如需获取 YY 远端分支，请运行 git fetch yy。"
