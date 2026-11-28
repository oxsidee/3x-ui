import { theme as antdTheme } from 'antd';
import type { ThemeConfig } from 'antd';

import { FONT_MONO, FONT_SANS, PALETTE } from './palette';

type Tone = { soft: string; border: string; solid: string; text: string };

const NEUTRAL: Tone = {
  soft: PALETTE.fill,
  border: PALETTE.lineStrong,
  solid: PALETTE.paper,
  text: PALETTE.paper,
};
const MUTED: Tone = {
  soft: 'rgba(156, 156, 152, 0.12)',
  border: 'rgba(156, 156, 152, 0.35)',
  solid: PALETTE.fog,
  text: PALETTE.fog,
};
const DANGER: Tone = {
  soft: 'rgba(255, 59, 59, 0.12)',
  border: 'rgba(255, 59, 59, 0.4)',
  solid: PALETTE.red,
  text: PALETTE.red,
};
const OK: Tone = {
  soft: 'rgba(61, 214, 140, 0.12)',
  border: 'rgba(61, 214, 140, 0.35)',
  solid: PALETTE.green,
  text: PALETTE.green,
};
const WARN: Tone = {
  soft: 'rgba(242, 180, 75, 0.12)',
  border: 'rgba(242, 180, 75, 0.38)',
  solid: PALETTE.amber,
  text: PALETTE.amber,
};

const PRESET_TONES: Record<string, Tone> = {
  blue: NEUTRAL,
  geekblue: NEUTRAL,
  cyan: NEUTRAL,
  purple: MUTED,
  magenta: MUTED,
  pink: MUTED,
  red: DANGER,
  volcano: DANGER,
  green: OK,
  lime: OK,
  orange: WARN,
  gold: WARN,
  yellow: WARN,
};

function presetTokens(): Record<string, string> {
  const tokens: Record<string, string> = {};
  for (const [name, tone] of Object.entries(PRESET_TONES)) {
    for (const key of [name, `${name}-`]) {
      tokens[`${key}1`] = tone.soft;
      tokens[`${key}3`] = tone.border;
      tokens[`${key}6`] = tone.solid;
      tokens[`${key}7`] = tone.text;
    }
  }
  return tokens;
}

export function buildIScreationTheme(): ThemeConfig {
  return {
    hashed: false,
    cssVar: { key: 'xui' },
    algorithm: antdTheme.darkAlgorithm,
    token: {
      ...presetTokens(),
      colorPrimary: PALETTE.red,
      colorPrimaryHover: '#FF5C5C',
      colorPrimaryActive: PALETTE.deepRed,
      colorPrimaryBg: PALETTE.fill,
      colorPrimaryBgHover: 'rgba(244, 244, 242, 0.1)',
      colorPrimaryBorder: PALETTE.lineStrong,
      colorPrimaryText: PALETTE.paper,
      colorBgBase: PALETTE.ink,
      colorBgLayout: PALETTE.ink,
      colorBgContainer: PALETTE.graphite,
      colorBgElevated: PALETTE.raised,
      colorBgSpotlight: PALETTE.paper,
      colorTextBase: PALETTE.paper,
      colorText: PALETTE.paper,
      colorTextSecondary: PALETTE.fog,
      colorTextTertiary: PALETTE.fog,
      colorTextDescription: PALETTE.fog,
      colorTextPlaceholder: 'rgba(156, 156, 152, 0.7)',
      colorTextLightSolid: PALETTE.ink,
      colorBorder: 'rgba(244, 244, 242, 0.18)',
      colorBorderSecondary: PALETTE.line,
      colorSplit: PALETTE.line,
      colorError: PALETTE.red,
      colorSuccess: PALETTE.green,
      colorWarning: PALETTE.amber,
      colorInfo: PALETTE.paper,
      colorInfoBg: PALETTE.fill,
      colorInfoBorder: PALETTE.lineStrong,
      colorLink: PALETTE.paper,
      colorLinkHover: PALETTE.red,
      colorLinkActive: PALETTE.red,
      fontFamily: FONT_SANS,
      fontFamilyCode: FONT_MONO,
      borderRadius: 14,
      borderRadiusLG: 24,
      borderRadiusSM: 10,
      borderRadiusXS: 6,
      controlHeight: 40,
      controlHeightLG: 52,
      controlHeightSM: 30,
      controlOutline: 'transparent',
      motionEaseOut: 'cubic-bezier(0.16, 0.84, 0.2, 1)',
      motionEaseInOut: 'cubic-bezier(0.7, 0, 0.2, 1)',
      boxShadow: '0 24px 64px -24px rgba(0, 0, 0, 0.8)',
      boxShadowSecondary: '0 24px 64px -24px rgba(0, 0, 0, 0.8)',
      boxShadowTertiary: 'none',
    },
    components: {
      Layout: {
        bodyBg: 'transparent',
        headerBg: 'transparent',
        headerColor: PALETTE.paper,
        footerBg: 'transparent',
        siderBg: 'transparent',
        triggerBg: PALETTE.graphite,
        triggerColor: PALETTE.paper,
      },
      Menu: {
        itemBg: 'transparent',
        itemColor: PALETTE.fog,
        itemHoverColor: PALETTE.paper,
        itemHoverBg: PALETTE.fill,
        itemSelectedBg: PALETTE.paper,
        itemSelectedColor: PALETTE.ink,
        subMenuItemBg: 'transparent',
        itemBorderRadius: 999,
        darkItemBg: 'transparent',
        darkItemColor: PALETTE.fog,
        darkItemHoverBg: PALETTE.fill,
        darkItemHoverColor: PALETTE.paper,
        darkItemSelectedBg: PALETTE.paper,
        darkItemSelectedColor: PALETTE.ink,
        darkSubMenuItemBg: 'transparent',
        darkPopupBg: PALETTE.raised,
      },
      Button: {
        borderRadius: 999,
        borderRadiusLG: 999,
        borderRadiusSM: 999,
        primaryColor: PALETTE.ink,
        dangerColor: PALETTE.ink,
        primaryShadow: 'none',
        defaultShadow: 'none',
        dangerShadow: 'none',
        defaultBg: 'transparent',
        defaultColor: PALETTE.paper,
        defaultHoverBg: PALETTE.paper,
        defaultHoverColor: PALETTE.ink,
        defaultHoverBorderColor: PALETTE.paper,
        defaultActiveBg: PALETTE.paper,
        defaultActiveColor: PALETTE.ink,
        defaultActiveBorderColor: PALETTE.paper,
        fontWeight: 600,
      },
      Card: {
        colorBgContainer: 'transparent',
        headerBg: 'transparent',
        actionsBg: 'transparent',
        borderRadiusLG: 24,
        colorBorderSecondary: PALETTE.line,
      },
      Modal: {
        borderRadiusLG: 32,
        contentBg: PALETTE.graphite,
        headerBg: PALETTE.graphite,
        titleFontSize: 22,
      },
      Table: {
        colorBgContainer: 'transparent',
        headerBg: 'transparent',
        headerColor: PALETTE.fog,
        headerSplitColor: 'transparent',
        rowHoverBg: PALETTE.fill,
        rowSelectedBg: 'rgba(244, 244, 242, 0.08)',
        rowSelectedHoverBg: 'rgba(244, 244, 242, 0.12)',
        borderColor: PALETTE.line,
      },
      Tabs: {
        inkBarColor: PALETTE.red,
        itemColor: PALETTE.fog,
        itemHoverColor: PALETTE.paper,
        itemSelectedColor: PALETTE.paper,
        itemActiveColor: PALETTE.paper,
      },
      Tag: {
        borderRadiusSM: 999,
        defaultBg: PALETTE.fill,
        defaultColor: PALETTE.paper,
      },
      Switch: {
        colorPrimary: PALETTE.paper,
        colorPrimaryHover: '#FFFFFF',
        handleBg: PALETTE.ink,
      },
      Checkbox: {
        colorPrimary: PALETTE.paper,
        colorPrimaryHover: '#FFFFFF',
        colorWhite: PALETTE.ink,
      },
      Radio: {
        colorPrimary: PALETTE.paper,
        colorPrimaryHover: '#FFFFFF',
        buttonSolidCheckedBg: PALETTE.paper,
        buttonSolidCheckedHoverBg: '#FFFFFF',
        buttonSolidCheckedActiveBg: PALETTE.paper,
        buttonSolidCheckedColor: PALETTE.ink,
        dotColorDisabled: PALETTE.fog,
      },
      Segmented: {
        trackBg: PALETTE.fill,
        itemColor: PALETTE.fog,
        itemSelectedBg: PALETTE.paper,
        itemSelectedColor: PALETTE.ink,
        borderRadius: 999,
        borderRadiusSM: 999,
        borderRadiusLG: 999,
      },
      Input: {
        activeBorderColor: PALETTE.paper,
        hoverBorderColor: PALETTE.lineStrong,
        activeShadow: 'none',
        activeBg: PALETTE.well,
        hoverBg: PALETTE.well,
        colorBgContainer: PALETTE.well,
      },
      InputNumber: {
        activeBorderColor: PALETTE.paper,
        hoverBorderColor: PALETTE.lineStrong,
        activeShadow: 'none',
        colorBgContainer: PALETTE.well,
      },
      Select: {
        activeBorderColor: PALETTE.paper,
        hoverBorderColor: PALETTE.lineStrong,
        activeOutlineColor: 'transparent',
        selectorBg: PALETTE.well,
        optionSelectedBg: PALETTE.paper,
        optionSelectedColor: PALETTE.well,
        optionActiveBg: PALETTE.fill,
        colorBgContainer: PALETTE.well,
      },
      DatePicker: {
        activeBorderColor: PALETTE.paper,
        hoverBorderColor: PALETTE.lineStrong,
        activeShadow: 'none',
        colorBgContainer: PALETTE.well,
      },
      Progress: { defaultColor: PALETTE.paper, remainingColor: PALETTE.line },
      Pagination: { itemActiveBg: PALETTE.paper },
      Statistic: { contentFontSize: 22, titleFontSize: 11 },
      Tooltip: { borderRadius: 10 },
      Collapse: { headerBg: 'transparent', contentBg: 'transparent' },
    },
  };
}
