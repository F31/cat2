import { Image, Text, View } from '@tarojs/components'
import type { DetailData } from '@catcube/api-client'
import { useMediaURL } from '../hooks/useMediaURL'
import DictText from './DictText'

export default function ContentOwner({
  owner,
  onOpen,
}: {
  owner: NonNullable<DetailData['owner']>
  onOpen: () => void
}) {
  const avatarURL = useMediaURL(owner.avatar_file_id || '')
  const company = [owner.company, owner.job_title].filter(Boolean).join(' · ')
  return (
    <View className="cd-owner" onClick={onOpen}>
      <View className="cd-owner__head">
        {avatarURL ? <Image className="cd-owner__avatar" src={avatarURL} mode="aspectFill" /> : null}
        <View className="cd-owner__body">
          <Text className="cd-owner__name">{owner.name || '平台用户'}</Text>
          {company ? <Text className="cd-owner__sub">{company}</Text> : null}
          {owner.association ? <Text className="cd-owner__assoc">{owner.association}</Text> : null}
        </View>
      </View>
      {(owner.industry_codes?.length ?? 0) + (owner.need_codes?.length ?? 0) + (owner.offer_codes?.length ?? 0) > 0 ? (
        <View className="cd-owner__tags">
          {owner.industry_codes && owner.industry_codes.length > 0 ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--industry">行业：</Text>
              {owner.industry_codes.slice(0, 3).map((c) => (
                <DictText key={`i-${c}`} dimension="industry" code={c} />
              ))}
            </View>
          ) : null}
          {owner.offer_codes && owner.offer_codes.length > 0 ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--offer">供：</Text>
              {owner.offer_codes.slice(0, 2).map((c) => (
                <DictText key={`o-${c}`} dimension="cooperation_supply" code={c} />
              ))}
            </View>
          ) : null}
          {owner.need_codes && owner.need_codes.length > 0 ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--need">需：</Text>
              {owner.need_codes.slice(0, 2).map((c) => (
                <DictText key={`n-${c}`} dimension="cooperation_demand" code={c} />
              ))}
            </View>
          ) : null}
        </View>
      ) : null}
      {owner.advantage_field || owner.identity_tag ? (
        <View className="cd-owner__tags">
          {owner.advantage_field ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--advantage">优势：</Text>
              <Text className="cd-owner__value">{owner.advantage_field}</Text>
            </View>
          ) : null}
          {owner.identity_tag ? (
            <View className="cd-owner__group">
              <Text className="cd-owner__lab cd-owner__lab--identity">身份：</Text>
              <Text className="cd-owner__value">{owner.identity_tag}</Text>
            </View>
          ) : null}
        </View>
      ) : null}
    </View>
  )
}
