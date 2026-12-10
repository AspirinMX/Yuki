import { Globe } from 'lucide-react';
import { siAndroid, siApple, siDocker, siGithub, type SimpleIcon } from 'simple-icons';
import { AuroraFlutedStage } from './components/FlutedGlassBackdrop';
import { Navbar } from './components/Navbar';
import { NotFoundView } from './components/NotFoundView';
import { SimpleBrandIcon } from './components/SimpleBrandIcon';

const REPO_URL = 'https://github.com/AspirinMX/yuki';

type PlatformItem =
  | { name: string; href: string; brandIcon: SimpleIcon }
  | { name: string; href: string; kind: 'web' };

const PLATFORMS: readonly PlatformItem[] = [
  {
    name: 'Android',
    href: `${REPO_URL}/tree/main/frontend/app`,
    brandIcon: siAndroid,
  },
  {
    name: 'iOS',
    href: `${REPO_URL}/tree/main/frontend/app`,
    brandIcon: siApple,
  },
  {
    name: 'Web',
    href: `${REPO_URL}/tree/main/frontend/app`,
    kind: 'web',
  },
  {
    name: 'Docker',
    href: `${REPO_URL}/blob/main/docker-compose.yaml`,
    brandIcon: siDocker,
  },
];

const FOOTER_LINKS = [
  { label: '开源协议', href: `${REPO_URL}/blob/main/LICENSE` },
  {
    label: '部署文档',
    href: `${REPO_URL}/blob/main/README_zh-CN.md#%E8%87%AA%E9%83%A8%E7%BD%B2%E6%8C%87%E5%8D%97`,
  },
  { label: '问题反馈', href: `${REPO_URL}/issues` },
] as const;

function isHomePath(pathname: string): boolean {
  const normalized = pathname.replace(/\/+$/, '') || '/';
  return normalized === '/' || normalized === '/index.html';
}

export default function App() {
  const isHome =
    typeof window === 'undefined' ? true : isHomePath(window.location.pathname);

  return (
    <div className="flex min-h-dvh w-full flex-col bg-white">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-50 focus:rounded-lg focus:bg-neutral-950 focus:px-3 focus:py-2 focus:text-sm focus:font-semibold focus:text-white focus:outline-none"
      >
        跳到主要内容
      </a>

      <Navbar isHome={isHome} />

      {!isHome ? (
        <NotFoundView />
      ) : (
        <AuroraFlutedStage
          id="main-content"
          className="relative flex flex-1 flex-col justify-between px-4 pb-6 pt-10 sm:px-8 sm:pb-8 sm:pt-12"
        >
          {/* Centered Single-Screen Hero with Soft Optical Glare Typography */}
          <section
            aria-labelledby="hero-heading"
            className="relative z-10 flex flex-1 flex-col items-center justify-center py-6 text-center"
          >
            <div className="hero-glare-wrap animate-hero-1 max-w-[680px]">
              <div aria-hidden="true" className="heading-1 hero-glare-bloom-soft">
                开源、可自部署的
                <br />
                Muse / Grok Bot
              </div>
              <h1 id="hero-heading" className="heading-1 hero-glare-text">
                开源、可自部署的
                <br />
                Muse / Grok Bot
              </h1>
            </div>

            <p className="title-2 hero-subtitle-glare animate-hero-2 mt-4 max-w-[680px] sm:mt-6">
              不再是像 ChatGPT 那样的一问一答：能在云端沙箱里操作浏览器与代码完成复杂任务，持续记住你的习惯与上下文，还能主动找你聊天。
            </p>

            <div className="animate-hero-3 mt-8 flex flex-col items-center gap-3 sm:mt-10">
              <a
                href={REPO_URL}
                target="_blank"
                rel="noopener noreferrer"
                className="hero-pill-cta button-lg inline-flex h-14 items-center justify-center gap-3 rounded-full px-8 sm:h-16 sm:px-10 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white focus-visible:ring-offset-2 focus-visible:ring-offset-blue-700"
              >
                <SimpleBrandIcon icon={siGithub} size={22} />
                <span>前往 GitHub 获取</span>
              </a>

              <p
                className="caption-2 text-white/85"
                style={{ textShadow: '0 0 12px rgba(255, 255, 255, 0.36)' }}
              >
                MIT 开源 · 支持自部署
              </p>
            </div>
          </section>

          {/* Lower Platform Strip & Minimal Footer */}
          <div className="animate-hero-4 relative z-10 flex flex-col items-center gap-6 pt-4">
            <ul
              aria-label="支持平台"
              className="flex flex-wrap items-center justify-center gap-x-6 gap-y-2 sm:gap-x-8"
            >
              {PLATFORMS.map((platform) => (
                <li key={platform.name}>
                  <a
                    href={platform.href}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="caption-1 inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-slate-900/70 transition-colors duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] hover:text-slate-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-900/40"
                  >
                    {'brandIcon' in platform ? (
                      <SimpleBrandIcon icon={platform.brandIcon} size={17} />
                    ) : (
                      <Globe size={17} strokeWidth={1.85} aria-hidden="true" />
                    )}
                    <span>{platform.name}</span>
                  </a>
                </li>
              ))}
            </ul>

            <footer className="flex flex-col items-center gap-1 text-center">
              <div className="flex flex-wrap items-center justify-center gap-x-2 gap-y-1">
                {FOOTER_LINKS.map((item, idx) => (
                  <span key={item.label} className="inline-flex items-center gap-2">
                    {idx > 0 && (
                      <span aria-hidden="true" className="caption-5 text-slate-900/35">
                        |
                      </span>
                    )}
                    <a
                      href={item.href}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="caption-4 rounded px-1 py-0.5 text-slate-900/75 transition-colors duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] hover:text-slate-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-900/40"
                    >
                      {item.label}
                    </a>
                  </span>
                ))}
              </div>
              <p className="caption-5 text-slate-900/60">
                Copyright © 2026 Yuki · MIT License
              </p>
            </footer>
          </div>
        </AuroraFlutedStage>
      )}
    </div>
  );
}
