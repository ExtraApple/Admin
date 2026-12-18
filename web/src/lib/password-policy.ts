export const passwordRequirementsText = '至少 8 个字符、不超过 72 个 UTF-8 字节，包含大写、小写、数字、标点或符号中的至少三类，不能包含空白、控制字符或用户名。';

const utf8 = new TextEncoder();
const forbiddenCharacters = /[\p{Cc}\p{White_Space}]/u;
const passwordCategories = [/[\p{Lu}]/u, /[\p{Ll}]/u, /[\p{Nd}]/u, /[\p{P}\p{S}]/u];

export function validateNewPassword(value: string, username?: string): string | null {
  if ([...value].length < 8) return '密码至少需要 8 个字符。';
  if (utf8.encode(value).byteLength > 72) return '密码不能超过 72 个 UTF-8 字节。';
  if (forbiddenCharacters.test(value)) return '密码不能包含空白字符或控制字符。';
  if (passwordCategories.filter(category => category.test(value)).length < 3) return '密码需要包含大写、小写、数字、标点或符号中的至少三类。';
  const normalizedUsername = username?.trim();
  if (normalizedUsername && value.toLowerCase().includes(normalizedUsername.toLowerCase())) return '密码不能包含用户名。';
  return null;
}
