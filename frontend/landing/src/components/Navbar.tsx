import { useEffect, useState } from 'react';
import { YukiMark } from './YukiMark';

const REPO_URL = 'https://github.com/AspirinMX/yuki';

interface NavLinkItem {
  label: string;
  href: string;
  external?: boolean;
  current?: boolean;
}

const NAV_LINKS: readonly NavLinkItem[] = [
  { label: '首页', href: '/', current: true },
  { label: '开源仓库', href: REPO_URL, external: true },
  {
    label: '部署文档',
    href: `${REPO_URL}/blob/main/README_zh-CN.md#%E8%87%AA%E9%83%A8%E7%BD%B2%E6%8C%87%E5%8D%97`,
    external: true,
  },
  { label: '问题反馈', href: `${REPO_URL}/issues`, external: true },
];

export function Navbar({ isHome = true }: { isHome?: boolean }) {
  const [menuOpen, setMenuOpen] = useState(false);

  useEffect(() => {
    if (!menuOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setMenuOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [menuOpen]);

  return (
    <header className="relative z-30 h-16 w-full shrink-0 bg-white">
      <div className="mx-auto flex h-full w-full max-w-6xl items-center justify-between px-4 sm:px-8">
        <div className="flex items-center gap-8 sm:gap-12">
          <a
            href="/"
            className="inline-flex items-center gap-2 rounded-lg py-1 pr-2 text-neutral-950 transition-opacity duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] hover:opacity-80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#007AFF] focus-visible:ring-offset-2"
            aria-label="Yuki 首页"
          >
            <YukiMark className="h-7 w-7" />
            <span className="title-2 font-semibold tracking-tight text-neutral-950">Yuki</span>
          </a>

          <nav aria-label="主导航" className="hidden items-center gap-8 md:flex">
            {NAV_LINKS.map((item) => {
              const isCurrent = Boolean(item.current && isHome);
              return (
                <a
                  key={item.label}
                  href={item.href}
                  target={item.external ? '_blank' : undefined}
                  rel={item.external ? 'noopener noreferrer' : undefined}
                  aria-current={isCurrent ? 'page' : undefined}
                  className={`title-4 rounded-lg px-2 py-1 transition-colors duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#007AFF] focus-visible:ring-offset-2 ${
                    isCurrent
                      ? 'text-[#007AFF]'
                      : 'text-neutral-700 hover:text-neutral-950'
                  }`}
                >
                  {item.label}
                </a>
              );
            })}
          </nav>
        </div>

        <button
          type="button"
          onClick={() => setMenuOpen((prev) => !prev)}
          aria-expanded={menuOpen}
          aria-controls="mobile-nav-panel"
          aria-label={menuOpen ? '关闭菜单' : '打开菜单'}
          className="relative flex h-10 w-10 items-center justify-center rounded-lg text-neutral-800 transition-colors duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] hover:bg-neutral-100 active:scale-[0.98] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#007AFF] md:hidden"
        >
          <span
            className={`absolute h-0.5 w-5 rounded-full bg-current transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] ${
              menuOpen ? 'translate-y-0 rotate-45' : '-translate-y-1.5 rotate-0'
            }`}
          />
          <span
            className={`absolute h-0.5 w-5 rounded-full bg-current transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] ${
              menuOpen ? 'translate-y-0 -rotate-45' : 'translate-y-1.5 rotate-0'
            }`}
          />
        </button>
      </div>

      {/* Full-height translucent mobile menu panel with staggered link entrance */}
      <div
        id="mobile-nav-panel"
        aria-hidden={!menuOpen}
        className={`fixed inset-0 top-16 z-40 bg-white/95 backdrop-blur-xl transition-opacity duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] md:hidden ${
          menuOpen ? 'pointer-events-auto opacity-100' : 'pointer-events-none opacity-0'
        }`}
      >
        <nav aria-label="移动端导航" className="flex flex-col gap-3 px-6 pt-8">
          {NAV_LINKS.map((item, idx) => {
            const isCurrent = Boolean(item.current && isHome);
            return (
              <a
                key={item.label}
                href={item.href}
                tabIndex={menuOpen ? 0 : -1}
                target={item.external ? '_blank' : undefined}
                rel={item.external ? 'noopener noreferrer' : undefined}
                aria-current={isCurrent ? 'page' : undefined}
                onClick={() => setMenuOpen(false)}
                style={{
                  transitionDelay: menuOpen ? `${Math.min(idx * 60, 400)}ms` : '0ms',
                }}
                className={`heading-3 rounded-xl px-3 py-3 transition-[transform,opacity,color] duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#007AFF] ${
                  menuOpen ? 'translate-y-0 opacity-100' : 'translate-y-6 opacity-0'
                } ${isCurrent ? 'text-[#007AFF]' : 'text-neutral-900'}`}
              >
                {item.label}
              </a>
            );
          })}
        </nav>
      </div>
    </header>
  );
}
