import { describe, expect, it } from 'vitest';
import { validateNewPassword } from './password-policy';

describe('new-password input boundaries', () => {
  it('accepts exactly 72 UTF-8 bytes and rejects 73 without a character-count shortcut', () => {
    expect(validateNewPassword(`Aa1!${'x'.repeat(68)}`)).toBeNull();
    expect(validateNewPassword(`Aa1!${'x'.repeat(69)}`)).toContain('72');
    expect(validateNewPassword(`Aa1!${'界'.repeat(22)}ab`)).toBeNull();
    expect(validateNewPassword(`Aa1!${'界'.repeat(23)}`)).toContain('72');
    expect(validateNewPassword(`Aa1!${'😀'.repeat(17)}`)).toBeNull();
    expect(validateNewPassword(`Aa1!${'😀'.repeat(17)}a`)).toContain('72');
  });

  it('counts Unicode code points for the eight-character minimum', () => {
    expect(validateNewPassword('Aa1!界界界')).toContain('8');
    expect(validateNewPassword('Aa1!界界界界')).toBeNull();
    expect('Aa1!😀😀😀'.length).toBeGreaterThanOrEqual(8);
    expect(validateNewPassword('Aa1!😀😀😀')).toContain('8');
    expect(validateNewPassword('Aa1!😀😀😀😀')).toBeNull();
  });

  it('rejects Unicode whitespace and control characters without trimming', () => {
    for (const candidate of [
      ' Aa1!xxxx',
      'Aa1!xxxx ',
      'Aa1! xxxx',
      'Aa1!\txxxx',
      'Aa1!\nxxxx',
      'Aa1!\rxxxx',
      'Aa1!\0xxxx',
      'Aa1!\u00a0xxxx',
      'Aa1!\u3000xxxx',
    ]) {
      expect(validateNewPassword(candidate)).toContain('空白');
    }
  });

  it('requires three Unicode letter, decimal digit, and punctuation-or-symbol categories', () => {
    expect(validateNewPassword('Ää١!!!!!')).toBeNull();
    expect(validateNewPassword('Ää一二三四五六')).toContain('三类');
    expect(validateNewPassword('abcdefgh')).toContain('三类');
    expect(validateNewPassword('12345678')).toContain('三类');
  });

  it('retains full-width non-whitespace input without NFKC normalization', () => {
    expect(validateNewPassword('Ａａ１xyz!!')).toBeNull();
    expect(validateNewPassword('Ａａ１'.repeat(8))).toBeNull();
    expect(validateNewPassword('Ａａ１'.repeat(9))).toContain('72');
  });

  it('rejects passwords containing the trimmed username case-insensitively and ignores blank usernames', () => {
    expect(validateNewPassword('MyOperator1!', 'operator')).toContain('用户名');
    expect(validateNewPassword('MyOperator1!', ' operator ')).toContain('用户名');
    expect(validateNewPassword('MyOperator1!', 'alice')).toBeNull();
    expect(validateNewPassword('MyOperator1!', '')).toBeNull();
    expect(validateNewPassword('MyOperator1!', '   ')).toBeNull();
    expect(validateNewPassword('MyOperator1!', undefined)).toBeNull();
  });
});
