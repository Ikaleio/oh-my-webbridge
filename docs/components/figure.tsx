"use client";

import { ImageZoom } from "fumadocs-ui/components/image-zoom";
import { assetPath } from "@/lib/shared";

/**
 * Framed diagram or benchmark chart from `public/media`, with click-to-zoom and optional caption.
 */
export function Figure({
  src,
  alt,
  caption,
  width = 1280,
  height = 520,
}: {
  src: string;
  alt: string;
  caption?: string;
  width?: number;
  height?: number;
}) {
  const resolved = src.startsWith("/") ? assetPath(src) : src;
  return (
    <figure className="omw-figure not-prose">
      <ImageZoom
        alt={alt}
        className="omw-figure-img"
        height={height}
        src={resolved}
        width={width}
      />
      {caption !== undefined && <figcaption className="omw-figure-caption">{caption}</figcaption>}
    </figure>
  );
}
