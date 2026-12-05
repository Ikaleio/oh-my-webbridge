"use client";

import { ImageZoom } from "fumadocs-ui/components/image-zoom";
import { assetPath } from "@/lib/shared";

function inferDarkSrc(src: string): string | undefined {
  if (
    src.endsWith(".png") &&
    !src.endsWith(".dark.png") &&
    (src.startsWith("/media/diagrams/") || src.startsWith("/media/benchmarks/"))
  ) {
    return `${src.slice(0, -4)}.dark.png`;
  }
  return undefined;
}

/**
 * Framed diagram or benchmark chart from `public/media`, with click-to-zoom,
 * optional caption, and automatic light/dark-theme switching via `.dark` utility classes.
 */
export function Figure({
  src,
  darkSrc,
  alt,
  caption,
  width = 1280,
  height = 520,
}: {
  src: string;
  darkSrc?: string;
  alt: string;
  caption?: string;
  width?: number;
  height?: number;
}) {
  const effectiveDark = darkSrc ?? inferDarkSrc(src);
  const resolvedLight = src.startsWith("/") ? assetPath(src) : src;
  const resolvedDark = effectiveDark
    ? effectiveDark.startsWith("/")
      ? assetPath(effectiveDark)
      : effectiveDark
    : undefined;
  return (
    <figure className="omw-figure not-prose">
      {resolvedDark ? (
        <>
          <ImageZoom
            alt={alt}
            className="omw-figure-img block dark:hidden"
            height={height}
            src={resolvedLight}
            width={width}
          />
          <ImageZoom
            alt={alt}
            className="omw-figure-img hidden dark:block"
            height={height}
            src={resolvedDark}
            width={width}
          />
        </>
      ) : (
        <ImageZoom
          alt={alt}
          className="omw-figure-img block"
          height={height}
          src={resolvedLight}
          width={width}
        />
      )}
      {caption !== undefined && <figcaption className="omw-figure-caption">{caption}</figcaption>}
    </figure>
  );
}
