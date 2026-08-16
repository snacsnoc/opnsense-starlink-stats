<?php

namespace OPNsense\Starlink\Api;

use OPNsense\Base\ApiMutableModelControllerBase;

class SettingsController extends ApiMutableModelControllerBase
{
    protected static $internalModelClass = 'OPNsense\\Starlink\\Starlink';
    protected static $internalModelName = 'starlink';
}
