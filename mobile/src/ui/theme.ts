// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { Platform, useColorScheme } from 'react-native';

// From skins/scry.yaml and assets/design/DESIGN.md. Orange means broken or
// destructive and nothing else; yellow asks for attention; blue informs; green
// is good. Corners are square.
const dark = {
  bg: '#141414',
  surface: '#1c1c1c',
  raised: '#262626',
  pressed: '#2e2e2e',
  line: '#444444',
  hairline: '#2e2e2e',
  text: '#e6e6e6',
  bright: '#ffffff',
  muted: '#a8a8a8',
  steel: '#7aa2cc',
  sage: '#72b58e',
  yellow: '#ffc21a',
  orange: '#f0703a',
  fill: '#ffc21a',
  onFill: '#141414',
  addBg: '#17241c',
  removeBg: '#2c1a13',
};

export type Theme = typeof dark;

// The same hues, darkened until text in them clears 4.5:1 on paper.
const light: Theme = {
  bg: '#fbfbf9',
  surface: '#f3f3f0',
  raised: '#e9e9e5',
  pressed: '#dededa',
  line: '#b4b4ae',
  hairline: '#deded9',
  text: '#1f1f1f',
  bright: '#000000',
  muted: '#5c5c58',
  steel: '#2c5d8f',
  sage: '#28694a',
  yellow: '#7a5600',
  orange: '#b03e0b',
  fill: '#ffc21a',
  onFill: '#141414',
  addBg: '#e3f1e8',
  removeBg: '#fae5db',
};

export function useTheme(): Theme {
  return useColorScheme() === 'light' ? light : dark;
}

export const mono = Platform.select({
  ios: 'Menlo',
  android: 'monospace',
  default: 'ui-monospace, "JetBrains Mono", Menlo, "DejaVu Sans Mono", monospace',
});

export const gutter = 16;
export const touch = 44;
