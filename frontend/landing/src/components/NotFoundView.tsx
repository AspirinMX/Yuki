import { ArrowLeft } from 'lucide-react';
import { AuroraFlutedStage } from './FlutedGlassBackdrop';

export function NotFoundView() {
  return (
    <AuroraFlutedStage
      id="main-content"
      className="relative flex flex-1 flex-col items-center justify-center px-6 py-12 text-center"
    >
      <div className="relative z-10 flex max-w-[680px] flex-col items-center gap-4">
        <p className="caption-1 tracking-widest text-white/85">404</p>
        <div className="hero-glare-wrap">
          <div aria-hidden="true" className="heading-1 hero-glare-bloom-soft">
            页面走丢了
          </div>
          <h1 className="heading-1 hero-glare-text">页面走丢了</h1>
        </div>
        <p className="title-2 hero-subtitle-glare">
          你访问的地址不存在，回到首页即可重新出发。
        </p>
        <a
          href="/"
          className="hero-pill-cta button-md mt-4 inline-flex items-center gap-2 rounded-full px-6 py-3 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white focus-visible:ring-offset-2 focus-visible:ring-offset-blue-700"
        >
          <ArrowLeft size={18} strokeWidth={2} aria-hidden="true" />
          <span>返回首页</span>
        </a>
      </div>
    </AuroraFlutedStage>
  );
}
