import { PALETTE } from './palette';

const FAVICON = `<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 64 64'><rect width='64' height='64' rx='17' fill='${PALETTE.paper}'/><g stroke='${PALETTE.red}' stroke-linecap='round' fill='none'><path d='M21 21V43' stroke-width='3.4'/><path d='M17 20H25M17 44H25' stroke-width='2.6'/></g><text x='41' y='44' font-family='Inter Tight, Arial, sans-serif' font-size='30' font-weight='800' text-anchor='middle' fill='${PALETTE.ink}'>S</text></svg>`;

const MARKER = 'data-brand-head';

function addHeadElement(tag: 'link' | 'meta', attributes: Record<string, string>): void {
  const element = document.createElement(tag);
  element.setAttribute(MARKER, '');
  for (const [name, value] of Object.entries(attributes)) element.setAttribute(name, value);
  document.head.appendChild(element);
}

export function removeIScreationHead(): void {
  for (const element of document.head.querySelectorAll(`[${MARKER}]`)) element.remove();
}

export function applyIScreationHead(): void {
  removeIScreationHead();
  addHeadElement('link', {
    rel: 'icon',
    href: `data:image/svg+xml,${encodeURIComponent(FAVICON)}`,
  });
  addHeadElement('meta', { name: 'theme-color', content: PALETTE.ink });
}
