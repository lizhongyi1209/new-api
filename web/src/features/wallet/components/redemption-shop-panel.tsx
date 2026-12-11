/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import {
  CircleAlert,
  ClipboardPaste,
  ExternalLink,
  Gift,
  Loader2,
  ShoppingCart,
} from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { IconBadge } from '@/components/ui/icon-badge'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { TitledCard } from '@/components/ui/titled-card'
import { useIsMobile } from '@/hooks/use-mobile'

interface RedemptionShopPanelProps {
  shopLink: string
  redemptionEnabled: boolean
  redemptionCode: string
  onRedemptionCodeChange: (code: string) => void
  onRedeem: () => void
  redeeming: boolean
}

export function RedemptionShopPanel(props: RedemptionShopPanelProps) {
  const { t } = useTranslation()
  const isMobile = useIsMobile()

  const handlePaste = async () => {
    try {
      const text = await navigator.clipboard.readText()
      if (!text.trim()) {
        toast.error(t('Clipboard is empty'))
        return
      }
      props.onRedemptionCodeChange(text.trim())
    } catch {
      toast.error(t('Unable to read the clipboard. Please paste manually.'))
    }
  }

  const openShopButton = (
    <Button
      role='link'
      variant={isMobile ? 'default' : 'outline'}
      size={isMobile ? 'lg' : 'sm'}
      className={isMobile ? 'h-12 w-full gap-2 text-base' : 'w-full gap-2 sm:w-auto'}
      render={
        <a href={props.shopLink} target='_blank' rel='noopener noreferrer' />
      }
    >
      {isMobile ? t('Go to purchase') : t('Open in new window')}
      <ExternalLink className='h-4 w-4' />
    </Button>
  )

  return (
    <div className='grid gap-4 xl:grid-cols-[minmax(0,1fr)_360px] xl:items-start'>
      <TitledCard
        title={t('Buy Redemption Code')}
        description={
          isMobile
            ? t('After paying, copy the code and come back to redeem it')
            : t(
                'Choose an amount and pay below, then copy the code and redeem it on the right'
              )
        }
        icon={<ShoppingCart className='h-4 w-4' />}
        iconTone='success'
        disableHoverEffect
        action={isMobile ? null : openShopButton}
        contentClassName='space-y-4'
      >
        <Alert className='border-warning/40 bg-warning/10'>
          <CircleAlert className='text-warning' />
          <AlertTitle>
            {t('Redemption codes are not eligible for invoicing')}
          </AlertTitle>
          <AlertDescription>
            {t(
              'If you need an invoice, please contact an administrator for assistance.'
            )}
          </AlertDescription>
        </Alert>

        {isMobile ? (
          <div className='space-y-3'>
            {openShopButton}
            <p className='text-muted-foreground text-xs'>
              {t(
                'The purchase page opens in a new tab. This page stays open, so switch back after paying.'
              )}
            </p>
          </div>
        ) : (
          <iframe
            src={props.shopLink}
            title={t('Buy Redemption Code')}
            allow='clipboard-write'
            // The shop is cross-origin and needs its own origin for cookies and checkout.
            // oxlint-disable-next-line react/iframe-missing-sandbox
            sandbox='allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox allow-modals allow-top-navigation-by-user-activation'
            referrerPolicy='no-referrer-when-downgrade'
            className='bg-background h-[760px] w-full rounded-lg border'
          />
        )}
      </TitledCard>

      <div className='space-y-4 xl:sticky xl:top-4'>
        <Card data-card-hover='false' className='gap-0 py-0'>
          <CardContent className='space-y-3 p-4 sm:p-5'>
            <div className='flex items-center gap-2'>
              <IconBadge tone='warning' size='xs'>
                <Gift />
              </IconBadge>
              <Label
                htmlFor='shop-redemption-code'
                className='text-muted-foreground text-xs font-medium tracking-wider uppercase'
              >
                {t('Have a Code?')}
              </Label>
            </div>
            {props.redemptionEnabled ? (
              <>
                <div className='grid grid-cols-[minmax(0,1fr)_auto] gap-2'>
                  <Input
                    id='shop-redemption-code'
                    value={props.redemptionCode}
                    onChange={(e) =>
                      props.onRedemptionCodeChange(e.target.value)
                    }
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') props.onRedeem()
                    }}
                    placeholder={t('Enter your redemption code')}
                    className='h-10 min-w-0'
                  />
                  <Button
                    variant='outline'
                    onClick={handlePaste}
                    className='h-10 gap-1.5 px-3'
                  >
                    <ClipboardPaste className='h-4 w-4' />
                    {t('Paste')}
                  </Button>
                </div>
                <Button
                  onClick={props.onRedeem}
                  disabled={props.redeeming || !props.redemptionCode.trim()}
                  className='h-10 w-full'
                >
                  {props.redeeming && (
                    <Loader2 className='mr-2 h-4 w-4 animate-spin' />
                  )}
                  {t('Redeem')}
                </Button>
              </>
            ) : (
              <Alert>
                <AlertDescription>
                  {t(
                    'Redemption codes are disabled until the administrator confirms compliance terms.'
                  )}
                </AlertDescription>
              </Alert>
            )}
          </CardContent>
        </Card>

        <Card data-card-hover='false' className='gap-0 py-0'>
          <CardContent className='space-y-3 p-4 sm:p-5'>
            <p className='text-sm font-semibold'>{t('How to purchase')}</p>
            <ol className='text-muted-foreground list-decimal space-y-1.5 pl-5 text-sm'>
              <li>{t('Choose an amount on the purchase page and pay')}</li>
              <li>{t('Copy the redemption code you receive')}</li>
              <li>{t('Paste it above and click Redeem')}</li>
            </ol>
            {!isMobile && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'If payment does not work on this page, use Open in new window and come back to redeem after paying.'
                )}
              </p>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
