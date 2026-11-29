declare const __GTT_VERSION__: string | undefined;

export const APP_VERSION: string =
  typeof __GTT_VERSION__ === 'string' && __GTT_VERSION__.length > 0
    ? __GTT_VERSION__
    : '0.1.0-dev';
