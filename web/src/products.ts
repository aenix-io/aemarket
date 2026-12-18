// The sibling products in the sidebar: aemarket lists them in GET /api/me
// (AEMARKET_PRODUCTS), and the shell shows one only when the visitor has a
// role there. Each product's access URL is asked with the visitor's cookies
// of that product; a product that does not answer, refuses or gives no role
// stays hidden.

import { useEffect, useState } from "react";
import type { Product } from "./types";
import { ICON_NAMES, type IconName } from "./ui/icons";

/** Fetcher is the part of fetch the check uses. */
export type Fetcher = (url: string, init: RequestInit) => Promise<Pick<Response, "ok" | "status" | "json">>;

/** hasRole asks a product's access URL whether the visitor has a role there. */
export async function hasRole(p: Product, fetcher: Fetcher): Promise<boolean> {
  try {
    const res = await fetcher(p.access, { credentials: "include", headers: { Accept: "application/json" } });
    if (res.status !== 200) {
      return false;
    }
    const body = (await res.json()) as { role?: unknown } | null;
    return typeof body?.role === "string" && body.role !== "";
  } catch {
    return false;
  }
}

/** visibleProducts keeps the products whose access answers 200 with a
 *  role, in the configured order. */
export async function visibleProducts(products: Product[], fetcher: Fetcher): Promise<Product[]> {
  const shown = await Promise.all(products.map((p) => hasRole(p, fetcher)));
  return products.filter((_, i) => shown[i]);
}

/** productIcon is the product's icon, or a neutral one for a name the UI
 *  kit does not have. */
export function productIcon(p: Product): IconName {
  return (ICON_NAMES as readonly string[]).includes(p.icon) ? (p.icon as IconName) : "external";
}

/** isOtherOrigin reports an absolute address on another origin: the shell
 *  loads it as a page instead of routing to it. */
export function isOtherOrigin(href: string, origin = window.location.origin): boolean {
  try {
    return new URL(href, origin).origin !== origin;
  } catch {
    return false;
  }
}

/** useVisibleProducts is visibleProducts for the shell; it asks again when
 *  the list changes. */
export function useVisibleProducts(products: Product[] | undefined): Product[] {
  const [shown, setShown] = useState<Product[]>([]);
  const key = JSON.stringify(products ?? []);
  useEffect(() => {
    let live = true;
    const list = JSON.parse(key) as Product[];
    if (list.length === 0) {
      setShown([]);
      return;
    }
    void visibleProducts(list, (url, init) => fetch(url, init)).then((p) => live && setShown(p));
    return () => {
      live = false;
    };
  }, [key]);
  return shown;
}
