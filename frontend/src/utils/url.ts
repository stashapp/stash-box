export const cleanURL = (
  regexStr: string | undefined | null,
  url: string,
): string | undefined => {
  if (!regexStr) return;

  const regex = new RegExp(regexStr);
  const match = regex.exec(url);

  if (match == null || match.length < 2) {
    return match?.[1];
  } else {
    match.shift();
    return match.join("");
  }
};

export const getSafeRedirect = (redirect: string | null): string => {
  if (!redirect) return "/";

  try {
    const { origin, protocol } = window.location;
    const url = new URL(redirect, origin);
    if (url.origin !== origin || url.protocol !== protocol) return "/";

    // Keep the origin so a path beginning with // stays a path on navigation.
    return url.href;
  } catch {
    return "/";
  }
};
