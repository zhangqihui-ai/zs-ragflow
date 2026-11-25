import { getAvatarColors } from '../../web/src/utils/avatar-color';
import './account-avatar.css';

export type AccountProfile = {
  id?: string;
  nickname?: string;
  email?: string;
  avatar?: string | null;
  is_superuser?: boolean;
};

export function accountName(profile?: AccountProfile) {
  return profile?.nickname?.trim() || profile?.email?.trim() || '当前用户';
}

export function AccountAvatar({ profile, inMessage = false }: {
  profile?: AccountProfile;
  inMessage?: boolean;
}) {
  const name = accountName(profile);
  const colors = profile && getAvatarColors(profile.id || name);
  const avatar = profile?.avatar?.trim();

  return (
    <span className="account-avatar" data-colored={Boolean(colors)} data-message={inMessage}
      style={colors && { backgroundImage: `linear-gradient(to bottom, ${colors.from}, ${colors.to})` }}
      aria-hidden="true">
      {profile ? Array.from(name)[0]?.toUpperCase() : 'ZS'}
      {avatar && <img key={avatar} src={avatar} alt="" onError={(event) => { event.currentTarget.hidden = true; }} />}
    </span>
  );
}
