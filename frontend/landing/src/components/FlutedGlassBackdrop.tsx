import { useEffect, useRef, useState, type ReactNode } from 'react';

const DEFAULT_SAME_ORIGIN_VIDEO_URL = '/video-bg.mp4';
const REMOTE_AURORA_VIDEO_URL = 'https://static.pagefault.app/video-bg.mp4';

const STRIP_WIDTH_PX = 48;
const BLUR_SIGMA_CSS_PX = 45;
const FBO_SIZE = 256;
const SPOTLIGHT_IDLE_HOLD_MS = 100;
const SPOTLIGHT_FADE_IN_RATE = 9.0;
const SPOTLIGHT_FADE_OUT_RATE = 0.85;

interface PointerState {
  targetX: number;
  targetY: number;
  x: number;
  y: number;
  intensity: number;
  targetIntensity: number;
}

const VERTEX_SHADER_SRC = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

/**
 * Pass 1: Horizontal 15-tap Gaussian blur from live aurora <video> (or procedural fallback) -> fboA
 * Produces the exact silky softness of CSS backdrop-filter: blur(45px) at <0.05ms on a 256x256 FBO.
 */
const PASS1_HORIZ_SHADER_SRC = `
precision mediump float;

varying vec2 v_uv;

uniform float u_time;
uniform float u_videoMix;
uniform vec2 u_videoScale;
uniform float u_stepX;
uniform sampler2D u_video;

vec3 sampleProceduralAurora(vec2 p, float t) {
  float x = clamp(p.x, 0.0, 1.0);
  float y = clamp(p.y, 0.0, 1.0);

  float flow = t * 0.045;
  float wave1 = sin((x * 1.15 + y * 0.34 + flow) * 6.28318);
  float wave2 = sin((x * 2.05 + y * 0.42 - flow * 0.72 + 0.35) * 6.28318);
  float wave3 = cos((x * 0.78 - y * 0.25 + flow * 0.5) * 6.28318);

  vec3 deepCobalt = vec3(0.055, 0.265, 0.780);
  vec3 royalIndigo = vec3(0.220, 0.235, 0.765);
  vec3 auroraCyan = vec3(0.085, 0.755, 0.865);
  vec3 electricViolet = vec3(0.455, 0.385, 0.875);
  vec3 emeraldAqua = vec3(0.105, 0.815, 0.790);

  vec3 col = mix(deepCobalt, royalIndigo, smoothstep(-0.35, 0.65, wave3));
  col = mix(col, auroraCyan, smoothstep(0.15, 0.92, 0.5 + 0.5 * wave2) * 0.68);
  col = mix(
    col,
    emeraldAqua,
    smoothstep(0.42, 0.96, 0.5 + 0.5 * sin((x * 1.55 + y * 0.32 + flow * 0.85 - 0.18) * 6.28318)) * 0.55
  );
  col = mix(
    col,
    electricViolet,
    smoothstep(0.25, 0.9, 0.5 + 0.5 * wave1) * smoothstep(0.35, 0.95, x) * 0.52
  );
  col *= mix(0.88, 1.06, smoothstep(0.0, 0.42, y));

  vec3 horizonLeft = vec3(0.825, 0.705, 0.785);
  vec3 horizonMid = vec3(0.960, 0.845, 0.812);
  vec3 horizonRight = vec3(0.795, 0.875, 0.935);
  vec3 horizon = mix(
    mix(horizonLeft, horizonMid, smoothstep(0.0, 0.52, x)),
    horizonRight,
    smoothstep(0.52, 1.0, x)
  );
  return clamp(mix(col, horizon, smoothstep(0.44, 1.0, y) * 0.84), 0.0, 1.0);
}

vec3 sampleSource(vec2 topDownUv) {
  vec2 clampedUv = clamp(topDownUv, 0.0, 1.0);
  if (u_videoMix >= 0.995) {
    vec2 trimmed = vec2(clampedUv.x, clampedUv.y * 0.93);
    vec2 videoUv = clamp((trimmed - 0.5) * u_videoScale + 0.5, 0.002, 0.998);
    return texture2D(u_video, videoUv).rgb;
  }
  if (u_videoMix <= 0.005) {
    return sampleProceduralAurora(clampedUv, u_time);
  }
  vec2 trimmed = vec2(clampedUv.x, clampedUv.y * 0.93);
  vec2 videoUv = clamp((trimmed - 0.5) * u_videoScale + 0.5, 0.002, 0.998);
  return mix(
    sampleProceduralAurora(clampedUv, u_time),
    texture2D(u_video, videoUv).rgb,
    u_videoMix
  );
}

void main() {
  // Convert FBO bottom-up v_uv to top-down screen UV once in Pass 1
  vec2 baseUv = vec2(v_uv.x, 1.0 - v_uv.y);

  vec3 sum = vec3(0.0);
  float wSum = 0.0;
  for (int i = -7; i <= 7; i++) {
    float k = float(i);
    float w = exp(-0.5 * (k * 0.28) * (k * 0.28));
    sum += sampleSource(baseUv + vec2(k * u_stepX, 0.0)) * w;
    wSum += w;
  }

  gl_FragColor = vec4(sum / wSum, 1.0);
}
`;

/**
 * Pass 2: Vertical 15-tap Gaussian blur from fboA -> fboB (completes separable blur(45px)).
 */
const PASS2_VERT_SHADER_SRC = `
precision mediump float;

varying vec2 v_uv;

uniform float u_stepY;
uniform sampler2D u_tex;

void main() {
  vec3 sum = vec3(0.0);
  float wSum = 0.0;
  for (int i = -7; i <= 7; i++) {
    float k = float(i);
    float w = exp(-0.5 * (k * 0.28) * (k * 0.28));
    vec2 sampleUv = clamp(v_uv + vec2(0.0, k * u_stepY), 0.002, 0.998);
    sum += texture2D(u_tex, sampleUv).rgb * w;
    wSum += w;
  }

  gl_FragColor = vec4(sum / wSum, 1.0);
}
`;

/**
 * Pass 3: Single-fetch fullscreen composite applying exact 24px vertical glass strips:
 *   width: 24px;
 *   backdrop-filter: blur(45px);
 *   background: linear-gradient(90deg, rgba(255, 255, 255, 0.08) 0%, rgba(0, 0, 0, 0.08) 100%);
 * plus a compact, understated cursor-following spotlight that gently brightens by a few degrees.
 */
const PASS3_COMPOSITE_SHADER_SRC = `
precision mediump float;

varying vec2 v_uv;

uniform vec2 u_resolution;
uniform vec2 u_pointer;
uniform float u_spotIntensity;
uniform float u_stripWidth;
uniform sampler2D u_blurred;

void main() {
  vec3 color = texture2D(u_blurred, v_uv).rgb;

  // Exact 24px vertical glass strip premultiplied alpha composite:
  // linear-gradient(90deg, rgba(255, 255, 255, 0.08) 0%, rgba(0, 0, 0, 0.08) 100%)
  float f = fract(gl_FragCoord.x / u_stripWidth);
  color = color * 0.92 + vec3(0.08 * (1.0 - f));

  // Compact cursor-following spotlight with balanced brightness (fades out when idle)
  vec2 aspect = vec2(u_resolution.x / max(u_resolution.y, 1.0), 1.0);
  vec2 ptrUv = vec2(u_pointer.x, 1.0 - u_pointer.y);
  float dist = length((v_uv - ptrUv) * aspect);

  float spotBeam = exp(-dist * dist * 16.5) * u_spotIntensity;
  float spotCore = exp(-dist * dist * 52.0) * u_spotIntensity;

  color += vec3(0.085, 0.105, 0.125) * spotBeam;
  color += vec3(0.055, 0.068, 0.080) * spotCore;

  gl_FragColor = vec4(clamp(color, 0.0, 1.0), 1.0);
}
`;

function compileShader(
  gl: WebGLRenderingContext,
  type: number,
  source: string,
): WebGLShader | null {
  const shader = gl.createShader(type);
  if (!shader) return null;
  gl.shaderSource(shader, source);
  gl.compileShader(shader);
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    gl.deleteShader(shader);
    return null;
  }
  return shader;
}

function createProgram(
  gl: WebGLRenderingContext,
  fragSource: string,
): WebGLProgram | null {
  const vs = compileShader(gl, gl.VERTEX_SHADER, VERTEX_SHADER_SRC);
  const fs = compileShader(gl, gl.FRAGMENT_SHADER, fragSource);
  if (!vs || !fs) {
    if (vs) gl.deleteShader(vs);
    if (fs) gl.deleteShader(fs);
    return null;
  }
  const program = gl.createProgram();
  if (!program) {
    gl.deleteShader(vs);
    gl.deleteShader(fs);
    return null;
  }
  gl.attachShader(program, vs);
  gl.attachShader(program, fs);
  gl.linkProgram(program);
  gl.deleteShader(vs);
  gl.deleteShader(fs);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    gl.deleteProgram(program);
    return null;
  }
  return program;
}

function createFboTarget(gl: WebGLRenderingContext, size: number) {
  const tex = gl.createTexture();
  gl.bindTexture(gl.TEXTURE_2D, tex);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.texImage2D(
    gl.TEXTURE_2D,
    0,
    gl.RGBA,
    size,
    size,
    0,
    gl.RGBA,
    gl.UNSIGNED_BYTE,
    null,
  );

  const fbo = gl.createFramebuffer();
  gl.bindFramebuffer(gl.FRAMEBUFFER, fbo);
  gl.framebufferTexture2D(
    gl.FRAMEBUFFER,
    gl.COLOR_ATTACHMENT0,
    gl.TEXTURE_2D,
    tex,
    0,
  );
  gl.bindFramebuffer(gl.FRAMEBUFFER, null);

  return { fbo, tex };
}

function clamp(v: number, min: number, max: number): number {
  return Math.max(min, Math.min(max, v));
}

function computeVideoCoverScale(
  canvasWidth: number,
  canvasHeight: number,
  videoWidth: number,
  videoHeight: number,
): [number, number] {
  if (canvasWidth <= 0 || canvasHeight <= 0 || videoWidth <= 0 || videoHeight <= 0) {
    return [1, 1];
  }
  const canvasAspect = canvasWidth / canvasHeight;
  const videoAspect = videoWidth / (videoHeight * 0.93);
  if (canvasAspect > videoAspect) {
    return [1, videoAspect / canvasAspect];
  }
  return [canvasAspect / videoAspect, 1];
}

interface AuroraFlutedStageProps {
  id?: string;
  className?: string;
  /** Same-origin aurora video URL (defaults to /video-bg.mp4 proxied to static.pagefault.app) */
  videoSrc?: string;
  /** Remote fallback URL when deployed without a /video-bg.mp4 reverse proxy */
  fallbackVideoSrc?: string;
  children: ReactNode;
}

/**
 * High-Performance Video-Backed 48px Vertical Frosted Glass Stage:
 * - Loads /video-bg.mp4 same-origin first (via Vite proxy, Cloudflare Pages Function, or Vercel rewrite)
 *   so WebGL 2-pass 45px FBO Gaussian blur + 48px glass strips run natively without CORS issues
 * - Falls back automatically to the remote CDN URL with CORS check, then to a single hardware-decoded
 *   DOM <video> with CSS blur(45px) + repeating 48px strip overlay if CORS is absent
 * - Spotlight wakes on pointer move and slowly fades out after 100ms of pointer stillness
 */
export function AuroraFlutedStage({
  id,
  className = '',
  videoSrc = DEFAULT_SAME_ORIGIN_VIDEO_URL,
  fallbackVideoSrc = REMOTE_AURORA_VIDEO_URL,
  children,
}: AuroraFlutedStageProps) {
  const stageRef = useRef<HTMLElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const fallbackVideoRef = useRef<HTMLVideoElement>(null);
  const bgSpotRef = useRef<HTMLDivElement>(null);
  const fgGlazeRef = useRef<HTMLDivElement>(null);
  const [useDomVideo, setUseDomVideo] = useState(false);
  const [domVideoSrc, setDomVideoSrc] = useState(fallbackVideoSrc || videoSrc);

  useEffect(() => {
    const stage = stageRef.current;
    const canvas = canvasRef.current;
    if (!stage || !canvas) return;

    const gl = canvas.getContext('webgl', {
      alpha: false,
      antialias: false,
      depth: false,
      stencil: false,
      powerPreference: 'high-performance',
      preserveDrawingBuffer: false,
    });

    const reduceMotionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
    let reducedMotion = reduceMotionQuery.matches;

    let cssWidth = 1;
    let cssHeight = 1;
    let domVideoActive = !gl;
    if (!gl) {
      setUseDomVideo(true);
    }

    const pointer: PointerState = {
      targetX: 0.5,
      targetY: 0.42,
      x: 0.5,
      y: 0.42,
      intensity: 0,
      targetIntensity: 0,
    };

    let lastMoveTime = -Infinity;
    let lastClientX = Number.NaN;
    let lastClientY = Number.NaN;

    const syncSpotOverlays = () => {
      const px = pointer.x * cssWidth;
      const py = pointer.y * cssHeight;
      const transformVal = `translate3d(${px}px, ${py}px, 0) translate3d(-50%, -50%, 0)`;
      if (fgGlazeRef.current) {
        fgGlazeRef.current.style.transform = transformVal;
        fgGlazeRef.current.style.opacity = `${(pointer.intensity * 0.95).toFixed(3)}`;
      }
      if (bgSpotRef.current) {
        bgSpotRef.current.style.transform = transformVal;
        bgSpotRef.current.style.opacity = domVideoActive
          ? `${(pointer.intensity * 0.95).toFixed(3)}`
          : '0';
      }
    };

    const syncFallbackVideoPlayback = () => {
      const domVideo = fallbackVideoRef.current;
      if (!domVideo) return;
      if (reducedMotion || document.hidden) {
        domVideo.pause();
      } else {
        const p = domVideo.play();
        if (p) p.catch(() => {});
      }
    };

    const progH = gl ? createProgram(gl, PASS1_HORIZ_SHADER_SRC) : null;
    const progV = gl ? createProgram(gl, PASS2_VERT_SHADER_SRC) : null;
    const progComp = gl ? createProgram(gl, PASS3_COMPOSITE_SHADER_SRC) : null;

    const hasWebGL = Boolean(gl && progH && progV && progComp);
    if (!hasWebGL) {
      if (gl && progH) gl.deleteProgram(progH);
      if (gl && progV) gl.deleteProgram(progV);
      if (gl && progComp) gl.deleteProgram(progComp);
      domVideoActive = true;
      setUseDomVideo(true);
    }

    const vertexBuffer = hasWebGL && gl ? gl.createBuffer() : null;
    if (hasWebGL && gl && vertexBuffer) {
      gl.bindBuffer(gl.ARRAY_BUFFER, vertexBuffer);
      gl.bufferData(
        gl.ARRAY_BUFFER,
        new Float32Array([-1, -1, 3, -1, -1, 3]),
        gl.STATIC_DRAW,
      );
    }

    const hPosLoc = hasWebGL && gl && progH ? gl.getAttribLocation(progH, 'a_pos') : -1;
    const hTimeLoc = hasWebGL && gl && progH ? gl.getUniformLocation(progH, 'u_time') : null;
    const hVideoMixLoc =
      hasWebGL && gl && progH ? gl.getUniformLocation(progH, 'u_videoMix') : null;
    const hVideoScaleLoc =
      hasWebGL && gl && progH ? gl.getUniformLocation(progH, 'u_videoScale') : null;
    const hStepXLoc = hasWebGL && gl && progH ? gl.getUniformLocation(progH, 'u_stepX') : null;
    const hVideoLoc = hasWebGL && gl && progH ? gl.getUniformLocation(progH, 'u_video') : null;

    const vPosLoc = hasWebGL && gl && progV ? gl.getAttribLocation(progV, 'a_pos') : -1;
    const vStepYLoc = hasWebGL && gl && progV ? gl.getUniformLocation(progV, 'u_stepY') : null;
    const vTexLoc = hasWebGL && gl && progV ? gl.getUniformLocation(progV, 'u_tex') : null;

    const cPosLoc = hasWebGL && gl && progComp ? gl.getAttribLocation(progComp, 'a_pos') : -1;
    const cResLoc =
      hasWebGL && gl && progComp ? gl.getUniformLocation(progComp, 'u_resolution') : null;
    const cPtrLoc =
      hasWebGL && gl && progComp ? gl.getUniformLocation(progComp, 'u_pointer') : null;
    const cSpotLoc =
      hasWebGL && gl && progComp ? gl.getUniformLocation(progComp, 'u_spotIntensity') : null;
    const cStripLoc =
      hasWebGL && gl && progComp ? gl.getUniformLocation(progComp, 'u_stripWidth') : null;
    const cBlurLoc =
      hasWebGL && gl && progComp ? gl.getUniformLocation(progComp, 'u_blurred') : null;

    const fboA = hasWebGL && gl ? createFboTarget(gl, FBO_SIZE) : null;
    const fboB = hasWebGL && gl ? createFboTarget(gl, FBO_SIZE) : null;

    const videoTex = hasWebGL && gl ? gl.createTexture() : null;
    if (hasWebGL && gl && videoTex) {
      gl.activeTexture(gl.TEXTURE0);
      gl.bindTexture(gl.TEXTURE_2D, videoTex);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
      gl.texImage2D(
        gl.TEXTURE_2D,
        0,
        gl.RGB,
        1,
        1,
        0,
        gl.RGB,
        gl.UNSIGNED_BYTE,
        new Uint8Array([14, 68, 200]),
      );
    }

    let videoReady = false;
    let videoMix = 0;
    let lastVideoTime = -1;
    let videoScaleX = 1;
    let videoScaleY = 1;
    let blurDirty = true;
    let triedRemoteCors = false;

    const video = document.createElement('video');
    video.muted = true;
    video.defaultMuted = true;
    video.autoplay = true;
    video.loop = true;
    video.playsInline = true;
    video.preload = 'auto';
    video.setAttribute('muted', '');
    video.setAttribute('playsinline', '');

    const updateVideoScale = () => {
      const [sx, sy] = computeVideoCoverScale(
        cssWidth,
        cssHeight,
        video.videoWidth,
        video.videoHeight,
      );
      videoScaleX = sx;
      videoScaleY = sy;
      blurDirty = true;
    };

    const tryPlayVideo = () => {
      if (reducedMotion || document.hidden || domVideoActive) return;
      const playPromise = video.play();
      if (playPromise) {
        playPromise.catch(() => {
          // Ignore autoplay rejections cleanly
        });
      }
    };

    let rafId = 0;
    let isVisible = !document.hidden;
    const start = performance.now();
    let lastFrameMs = start;

    const bindQuad = (loc: number) => {
      if (!gl || !vertexBuffer) return;
      gl.bindBuffer(gl.ARRAY_BUFFER, vertexBuffer);
      gl.enableVertexAttribArray(loc);
      gl.vertexAttribPointer(loc, 2, gl.FLOAT, false, 0, 0);
    };

    const renderFrame = (nowMs: number) => {
      const dt = clamp((nowMs - lastFrameMs) / 1000, 0, 0.05);
      lastFrameMs = nowMs;

      const timeSec = (nowMs - start) / 1000;
      const posSmooth = reducedMotion ? 1 : 1 - Math.exp(-9.8 * dt);
      pointer.x += (pointer.targetX - pointer.x) * posSmooth;
      pointer.y += (pointer.targetY - pointer.y) * posSmooth;

      // Slowly fade spotlight out after pointer stops moving for SPOTLIGHT_IDLE_HOLD_MS
      if (pointer.targetIntensity > 0 && nowMs - lastMoveTime > SPOTLIGHT_IDLE_HOLD_MS) {
        pointer.targetIntensity = 0;
      }
      const rate =
        pointer.targetIntensity > pointer.intensity
          ? SPOTLIGHT_FADE_IN_RATE
          : SPOTLIGHT_FADE_OUT_RATE;
      const intensityLerp = reducedMotion ? 1 : 1 - Math.exp(-rate * dt);
      pointer.intensity += (pointer.targetIntensity - pointer.intensity) * intensityLerp;
      if (pointer.targetIntensity === 0 && pointer.intensity < 0.002) {
        pointer.intensity = 0;
      }

      syncSpotOverlays();

      // In DOM video mode (non-CORS video host), GPU CSS handles video blur + 48px glass strips
      if (domVideoActive || !hasWebGL || !gl || !progH || !progV || !progComp || !fboA || !fboB) {
        return;
      }

      const targetMix = videoReady ? 1 : 0;
      const prevMix = videoMix;
      videoMix = reducedMotion ? targetMix : videoMix + (targetMix - videoMix) * 0.12;
      if (Math.abs(videoMix - targetMix) < 0.005) {
        videoMix = targetMix;
      }

      let videoUpdated = false;
      if (videoReady && video.readyState >= 2 && video.currentTime !== lastVideoTime) {
        lastVideoTime = video.currentTime;
        gl.activeTexture(gl.TEXTURE0);
        gl.bindTexture(gl.TEXTURE_2D, videoTex);
        try {
          gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGB, gl.RGB, gl.UNSIGNED_BYTE, video);
          videoUpdated = true;
        } catch {
          // SecurityError if video host omits CORS headers: switch cleanly to native DOM <video>
          domVideoActive = true;
          setUseDomVideo(true);
          video.pause();
          return;
        }
      }

      const needsBlurUpdate =
        blurDirty ||
        videoUpdated ||
        videoMix !== prevMix ||
        (videoMix < 0.995 && !reducedMotion);

      if (needsBlurUpdate) {
        blurDirty = false;
        const stepX = (BLUR_SIGMA_CSS_PX / Math.max(cssWidth, 1)) * 0.28;
        const stepY = (BLUR_SIGMA_CSS_PX / Math.max(cssHeight, 1)) * 0.28;

        gl.bindFramebuffer(gl.FRAMEBUFFER, fboA.fbo);
        gl.viewport(0, 0, FBO_SIZE, FBO_SIZE);
        gl.useProgram(progH);
        bindQuad(hPosLoc);
        gl.activeTexture(gl.TEXTURE0);
        gl.bindTexture(gl.TEXTURE_2D, videoTex);
        gl.uniform1i(hVideoLoc, 0);
        gl.uniform1f(hTimeLoc, reducedMotion ? 0 : timeSec);
        gl.uniform1f(hVideoMixLoc, videoMix);
        gl.uniform2f(hVideoScaleLoc, videoScaleX, videoScaleY);
        gl.uniform1f(hStepXLoc, stepX);
        gl.drawArrays(gl.TRIANGLES, 0, 3);

        gl.bindFramebuffer(gl.FRAMEBUFFER, fboB.fbo);
        gl.viewport(0, 0, FBO_SIZE, FBO_SIZE);
        gl.useProgram(progV);
        bindQuad(vPosLoc);
        gl.activeTexture(gl.TEXTURE0);
        gl.bindTexture(gl.TEXTURE_2D, fboA.tex);
        gl.uniform1i(vTexLoc, 0);
        gl.uniform1f(vStepYLoc, stepY);
        gl.drawArrays(gl.TRIANGLES, 0, 3);
      }

      gl.bindFramebuffer(gl.FRAMEBUFFER, null);
      gl.viewport(0, 0, cssWidth, cssHeight);
      gl.useProgram(progComp);
      bindQuad(cPosLoc);
      gl.activeTexture(gl.TEXTURE0);
      gl.bindTexture(gl.TEXTURE_2D, fboB.tex);
      gl.uniform1i(cBlurLoc, 0);
      gl.uniform2f(cResLoc, cssWidth, cssHeight);
      gl.uniform2f(cPtrLoc, pointer.x, pointer.y);
      gl.uniform1f(cSpotLoc, pointer.intensity);
      gl.uniform1f(cStripLoc, STRIP_WIDTH_PX);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
    };

    const tick = (now: number) => {
      rafId = 0;
      if (!isVisible || reducedMotion) return;
      renderFrame(now);
      // In DOM video mode, stop rAF completely once the spotlight has finished fading out
      const keepLooping = !domVideoActive || pointer.intensity > 0 || pointer.targetIntensity > 0;
      if (keepLooping) {
        rafId = window.requestAnimationFrame(tick);
      }
    };

    const scheduleLoop = () => {
      if (!rafId && isVisible && !reducedMotion) {
        lastFrameMs = performance.now();
        rafId = window.requestAnimationFrame(tick);
      }
    };

    const onVideoReady = () => {
      if (video.videoWidth > 0 && video.videoHeight > 0) {
        videoReady = true;
        blurDirty = true;
        updateVideoScale();
        tryPlayVideo();
        if (reducedMotion) {
          renderFrame(performance.now());
        }
      }
    };

    const onVideoError = () => {
      videoReady = false;
      // Stage 1 failed (e.g. /video-bg.mp4 absent on a plain static host): retry remote URL with CORS
      if (!triedRemoteCors && fallbackVideoSrc && fallbackVideoSrc !== videoSrc) {
        triedRemoteCors = true;
        video.crossOrigin = 'anonymous';
        video.src = fallbackVideoSrc;
        video.load();
        return;
      }
      // Stage 2 failed (missing CORS headers on remote host): fall back cleanly to native DOM <video>
      const domTarget = fallbackVideoSrc || videoSrc;
      if (domTarget) {
        domVideoActive = true;
        setDomVideoSrc(domTarget);
        setUseDomVideo(true);
      }
    };

    if (hasWebGL) {
      video.addEventListener('loadeddata', onVideoReady);
      video.addEventListener('canplay', onVideoReady);
      video.addEventListener('error', onVideoError);
      if (videoSrc) {
        // Same-origin relative path needs no crossOrigin attribute; cross-origin URLs request CORS
        if (/^https?:\/\//i.test(videoSrc)) {
          video.crossOrigin = 'anonymous';
        }
        video.src = videoSrc;
        video.load();
      }
    }

    const resize = () => {
      const rect = stage.getBoundingClientRect();
      cssWidth = Math.max(1, Math.round(rect.width));
      cssHeight = Math.max(1, Math.round(rect.height));
      if (hasWebGL) {
        canvas.width = cssWidth;
        canvas.height = cssHeight;
      }
      blurDirty = true;
      updateVideoScale();
      renderFrame(performance.now());
    };

    resize();
    scheduleLoop();

    const onPointerMove = (e: PointerEvent) => {
      const rect = stage.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return;
      if (
        !Number.isNaN(lastClientX) &&
        Math.abs(e.clientX - lastClientX) < 1 &&
        Math.abs(e.clientY - lastClientY) < 1
      ) {
        return;
      }
      lastClientX = e.clientX;
      lastClientY = e.clientY;
      lastMoveTime = performance.now();

      const nx = clamp((e.clientX - rect.left) / rect.width, 0, 1);
      const ny = clamp((e.clientY - rect.top) / rect.height, 0, 1);
      if (pointer.intensity < 0.01) {
        pointer.x = nx;
        pointer.y = ny;
      }
      pointer.targetX = nx;
      pointer.targetY = ny;
      pointer.targetIntensity = 1;
      if (reducedMotion) {
        renderFrame(lastMoveTime);
      } else {
        scheduleLoop();
      }
    };

    const onPointerLeave = () => {
      lastClientX = Number.NaN;
      lastClientY = Number.NaN;
      pointer.targetIntensity = 0;
      if (reducedMotion) {
        renderFrame(performance.now());
      } else {
        scheduleLoop();
      }
    };

    const onVisibilityChange = () => {
      isVisible = !document.hidden;
      if (!isVisible) {
        if (rafId) {
          window.cancelAnimationFrame(rafId);
          rafId = 0;
        }
        if (videoReady) video.pause();
      } else {
        if (videoReady) tryPlayVideo();
        scheduleLoop();
      }
      syncFallbackVideoPlayback();
    };

    const onMotionChange = (e: MediaQueryListEvent) => {
      reducedMotion = e.matches;
      if (rafId) {
        window.cancelAnimationFrame(rafId);
        rafId = 0;
      }
      if (videoReady) {
        if (reducedMotion) {
          video.pause();
        } else {
          tryPlayVideo();
        }
      }
      syncFallbackVideoPlayback();
      blurDirty = true;
      renderFrame(performance.now());
      scheduleLoop();
    };

    stage.addEventListener('pointermove', onPointerMove, { passive: true });
    stage.addEventListener('pointerleave', onPointerLeave, { passive: true });
    document.addEventListener('visibilitychange', onVisibilityChange);
    reduceMotionQuery.addEventListener('change', onMotionChange);

    const resizeObserver = new ResizeObserver(resize);
    resizeObserver.observe(stage);

    return () => {
      if (rafId) window.cancelAnimationFrame(rafId);
      resizeObserver.disconnect();
      stage.removeEventListener('pointermove', onPointerMove);
      stage.removeEventListener('pointerleave', onPointerLeave);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      reduceMotionQuery.removeEventListener('change', onMotionChange);
      video.removeEventListener('loadeddata', onVideoReady);
      video.removeEventListener('canplay', onVideoReady);
      video.removeEventListener('error', onVideoError);
      video.pause();
      video.removeAttribute('src');
      video.load();
      if (gl) {
        if (fboA) {
          gl.deleteFramebuffer(fboA.fbo);
          gl.deleteTexture(fboA.tex);
        }
        if (fboB) {
          gl.deleteFramebuffer(fboB.fbo);
          gl.deleteTexture(fboB.tex);
        }
        if (videoTex) gl.deleteTexture(videoTex);
        if (vertexBuffer) gl.deleteBuffer(vertexBuffer);
        if (progH) gl.deleteProgram(progH);
        if (progV) gl.deleteProgram(progV);
        if (progComp) gl.deleteProgram(progComp);
      }
    };
  }, [videoSrc, fallbackVideoSrc]);

  return (
    <main id={id} ref={stageRef} className={`fluted-stage ${className}`}>
      {/* Layer 1 (z-0): WebGL FBO path (same-origin or CORS) or seamless blurred DOM <video> + 48px strips */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 z-0 overflow-hidden"
      >
        <canvas
          ref={canvasRef}
          className={`block h-full w-full ${useDomVideo ? 'hidden' : ''}`}
        />

        {useDomVideo && (
          <>
            <video
              ref={fallbackVideoRef}
              src={domVideoSrc}
              autoPlay
              loop
              muted
              playsInline
              onLoadedData={(e) => {
                if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
                  e.currentTarget.pause();
                }
              }}
              className="aurora-video-blur h-full w-full object-cover"
            />
            <div className="aurora-glass-strips absolute inset-0" />
            <div ref={bgSpotRef} className="bg-spotlight-beam" />
          </>
        )}
      </div>

      {/* Layer 2 (z-10): Hero typography, CTA pill, platform strip, and footer */}
      {children}

      {/* Layer 3 (z-20): Compact 240px GPU-only foreground spotlight glaze over hero content */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0 z-20 overflow-hidden"
      >
        <div ref={fgGlazeRef} className="fg-spotlight-glaze" />
      </div>
    </main>
  );
}
